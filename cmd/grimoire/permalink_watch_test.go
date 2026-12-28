package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/quick"
	"time"

	"github.com/roboweaver/grimoire/internal/auth"
	"github.com/roboweaver/grimoire/internal/config"
	"github.com/roboweaver/grimoire/internal/content"
	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/roboweaver/grimoire/internal/registry"
	"github.com/roboweaver/grimoire/internal/render"
	"github.com/roboweaver/grimoire/internal/routing"
	"github.com/roboweaver/grimoire/internal/sanitize"
	"github.com/roboweaver/grimoire/internal/storage"
	"github.com/roboweaver/grimoire/internal/web"
)

// M27 PR 3: the permalink watcher over a SQLite fixture, built through
// buildServer exactly as main does. seedPagination gives posts post-01..post-25
// (2024-04-01 .. 2024-05-13, category x, author admin) and books.

const (
	watchPlain = "/%postname%/"
	watchDated = "/%year%/%monthnum%/%day%/%postname%/"
	watchBad   = "/%year%/%tag%/%postname%/" // %tag% is not served
)

type watchFixture struct {
	t     *testing.T
	repos *storage.Repositories
	deps  serverDeps
	srv   *web.Server
	rel   *web.Reloadable
	w     *permalinkWatcher
	logs  *bytes.Buffer
}

type watchOpts struct {
	adminPath string
	types     []config.PostTypeConfig
}

func newWatchFixture(t *testing.T, structure string, o watchOpts) *watchFixture {
	t.Helper()
	repos, dbCfg := newAssemblySQLite(t)
	seedPagination(t, repos, dbCfg.TablePrefix)
	cfg := config.Config{
		Theme:    "default",
		Database: dbCfg,
		Session:  config.SessionConfig{CookieName: "grimoire_session", TTLHours: 24},
		Media:    config.MediaConfig{UploadsDir: t.TempDir()},
		REST:     config.RESTConfig{PerPageMax: 100},
		Admin:    config.AdminConfig{Path: o.adminPath},
		Content:  config.ContentConfig{PostTypes: o.types},
	}
	themesDir := filepath.Join("..", "..", "themes")
	eng, err := render.Load(themesDir, cfg.Theme)
	if err != nil {
		t.Fatalf("render.Load: %v", err)
	}
	st, err := routing.Parse(structure, "", "")
	if err != nil {
		t.Fatalf("routing.Parse(%q): %v", structure, err)
	}
	reg, err := registry.Build(cfg.Content, st)
	if err != nil {
		t.Fatalf("registry.Build: %v", err)
	}
	logs := &bytes.Buffer{}
	deps := serverDeps{
		Repos:      repos,
		Config:     cfg,
		Log:        slog.New(slog.NewTextHandler(logs, nil)),
		Permalinks: st,
		Registry:   reg,
		Sessions: &auth.SessionManager{
			Users: repos.Users, Meta: repos.UserMeta, Sessions: repos.Sessions,
			TTL: cfg.Session.TTL(), Prefix: cfg.Database.TablePrefix,
		},
		ContentPolicy: sanitize.New(),
		Engine:        eng,
		ThemesDir:     themesDir,
	}
	srv, _, err := buildServer(deps)
	if err != nil {
		t.Fatalf("buildServer: %v", err)
	}
	rel := web.NewReloadable(srv.Routes())
	f := &watchFixture{t: t, repos: repos, deps: deps, srv: srv, rel: rel, logs: logs}
	f.w = newPermalinkWatcher(deps, srv, rel, permalinkKey{structure: structure})
	return f
}

func (f *watchFixture) setOption(name, value string) {
	f.t.Helper()
	if err := f.repos.OptionWriter.Set(context.Background(), name, value); err != nil {
		f.t.Fatalf("set %s: %v", name, err)
	}
}

func (f *watchFixture) get(path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Host = "example.test"
	rec := httptest.NewRecorder()
	f.rel.ServeHTTP(rec, req)
	return rec
}

func (f *watchFixture) restLink() string {
	f.t.Helper()
	rec := f.get("/wp-json/wp/v2/posts/1001")
	var obj map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &obj); err != nil {
		f.t.Fatalf("decode REST post: %v", err)
	}
	l, _ := obj["link"].(string)
	return l
}

func (f *watchFixture) check() {
	f.t.Helper()
	if err := f.w.Check(context.Background()); err != nil {
		f.t.Fatalf("Check: %v", err)
	}
}

func (f *watchFixture) count(substr string) int { return strings.Count(f.logs.String(), substr) }

func (f *watchFixture) wantServes(path string) {
	f.t.Helper()
	if rec := f.get(path); rec.Code != http.StatusOK {
		f.t.Errorf("GET %s = %d (Location %q), want 200", path, rec.Code, rec.Header().Get("Location"))
	}
}

func TestWatcherNoChangeDoesNothing(t *testing.T) {
	f := newWatchFixture(t, watchPlain, watchOpts{})
	f.setOption("permalink_structure", watchPlain)
	var reads atomic.Int64
	f.w.opts = content.NewOptionService(countingOptions{inner: f.repos.Options, n: &reads})
	before := f.rel
	f.check()
	if got := reads.Load(); got != 3 {
		t.Errorf("option reads = %d, want 3", got)
	}
	if f.logs.Len() != 0 {
		t.Errorf("a poll with no change logged: %s", f.logs.String())
	}
	if f.rel != before {
		t.Error("Reloadable replaced")
	}
	f.wantServes("/post-01/")
}

type countingOptions struct {
	inner domain.OptionRepository
	n     *atomic.Int64
}

func (c countingOptions) Get(ctx context.Context, name string) (string, error) {
	c.n.Add(1)
	return c.inner.Get(ctx, name)
}

func TestWatcherAppliesNewStructure(t *testing.T) {
	f := newWatchFixture(t, watchPlain, watchOpts{})
	f.setOption("permalink_structure", watchDated)
	f.check()
	f.wantServes("/2024/04/01/post-01/")
	rec := f.get("/post-01/")
	if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != "/2024/04/01/post-01/" {
		t.Errorf("old URL = %d %q, want 301 to the dated URL", rec.Code, rec.Header().Get("Location"))
	}
	if got := f.restLink(); got != "http://example.test/2024/04/01/post-01/" {
		t.Errorf("REST link = %q, want the dated URL", got)
	}
	if f.count("permalink reload: applied") != 1 {
		t.Errorf("want one INFO line for the reload, got logs:\n%s", f.logs.String())
	}
	// And back.
	f.setOption("permalink_structure", watchPlain)
	f.check()
	f.wantServes("/post-01/")
}

func TestWatcherAppliesBaseChange(t *testing.T) {
	f := newWatchFixture(t, watchPlain, watchOpts{})
	f.wantServes("/category/x/")
	f.setOption("category_base", "topics")
	f.check()
	f.wantServes("/topics/x")
	if rec := f.get("/category/x/"); rec.Code == http.StatusOK {
		t.Errorf("old category base still serves 200")
	}
	f.setOption("tag_base", "labels")
	f.check()
	f.wantServes("/labels/t")
}

func TestWatcherRefusesUnsupported(t *testing.T) {
	f := newWatchFixture(t, watchPlain, watchOpts{})
	f.setOption("permalink_structure", watchBad)
	f.check()
	f.wantServes("/post-01/")
	if f.count("level=ERROR") != 1 {
		t.Fatalf("want one ERROR, got logs:\n%s", f.logs.String())
	}
	f.check()
	if f.count("level=ERROR") != 1 || f.count("level=WARN") != 0 {
		t.Errorf("a second Check on the same bad value logged again:\n%s", f.logs.String())
	}
	f.setOption("permalink_structure", watchDated)
	f.check()
	f.wantServes("/2024/04/01/post-01/")
}

func TestWatcherRefusesRegistryConflict(t *testing.T) {
	no := false
	f := newWatchFixture(t, watchPlain, watchOpts{types: []config.PostTypeConfig{
		{Name: "blogpost", Slug: "blog", WithFront: &no},
	}})
	f.setOption("permalink_structure", "/blog/%postname%/")
	f.check()
	f.wantServes("/post-01/")
	if f.count("level=ERROR") != 1 {
		t.Errorf("want one ERROR, got logs:\n%s", f.logs.String())
	}
}

func TestWatcherRefusesAdminPathCollision(t *testing.T) {
	f := newWatchFixture(t, watchPlain, watchOpts{adminPath: "/blog"})
	f.setOption("permalink_structure", "/blog/%postname%/")
	f.check()
	f.wantServes("/post-01/")
	if f.count("level=ERROR") != 1 || !strings.Contains(f.logs.String(), "admin.path") {
		t.Errorf("want one ERROR naming admin.path, got logs:\n%s", f.logs.String())
	}
	f.setOption("permalink_structure", watchDated)
	f.check()
	f.wantServes("/2024/04/01/post-01/")
}

func TestWatcherRefusesPanic(t *testing.T) {
	f := newWatchFixture(t, watchPlain, watchOpts{})
	// A Server with no enricher panics in Routes() for a %category% structure.
	f.w.srv = web.NewServer(nil, nil, nil, nil, nil)
	f.setOption("permalink_structure", "/%category%/%postname%/")
	f.check()
	f.wantServes("/post-01/")
	if f.count("level=ERROR") != 1 {
		t.Errorf("want one ERROR, got logs:\n%s", f.logs.String())
	}
}

type errOptions struct{}

func (errOptions) Get(context.Context, string) (string, error) { return "", errors.New("db down") }

func TestWatcherOptionReadErrorKeepsHandler(t *testing.T) {
	f := newWatchFixture(t, watchDated, watchOpts{})
	f.w.opts = content.NewOptionService(errOptions{})
	if err := f.w.Check(context.Background()); err == nil {
		t.Fatal("Check returned nil on a read error")
	}
	f.wantServes("/2024/04/01/post-01/")
	if f.count("level=WARN") != 1 {
		t.Errorf("want one WARN, got logs:\n%s", f.logs.String())
	}
}

func TestWatcherSIGHUPForcesCheck(t *testing.T) {
	f := newWatchFixture(t, watchPlain, watchOpts{})
	f.setOption("permalink_structure", watchDated)
	ctx, cancel := context.WithCancel(context.Background())
	hup := make(chan os.Signal, 1)
	done := make(chan struct{})
	go func() { f.w.Run(ctx, 0, hup); close(done) }()
	hup <- os.Interrupt
	deadline := time.Now().Add(10 * time.Second)
	for f.get("/2024/04/01/post-01/").Code != http.StatusOK {
		if time.Now().After(deadline) {
			t.Fatal("SIGHUP did not apply the new structure")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
}

func TestWatcherIntervalZeroHasNoTicker(t *testing.T) {
	f := newWatchFixture(t, watchPlain, watchOpts{})
	var reads atomic.Int64
	f.w.opts = content.NewOptionService(countingOptions{inner: f.repos.Options, n: &reads})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { f.w.Run(ctx, 0, make(chan os.Signal)); close(done) }()
	time.Sleep(150 * time.Millisecond)
	cancel()
	<-done
	if reads.Load() != 0 {
		t.Errorf("option reads = %d with interval 0, want 0", reads.Load())
	}
}

func TestWatcherPollsOnInterval(t *testing.T) {
	f := newWatchFixture(t, watchPlain, watchOpts{})
	f.setOption("permalink_structure", watchDated)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { f.w.Run(ctx, 20*time.Millisecond, make(chan os.Signal)); close(done) }()
	deadline := time.Now().Add(10 * time.Second)
	for f.get("/2024/04/01/post-01/").Code != http.StatusOK {
		if time.Now().After(deadline) {
			t.Fatal("the interval poll did not apply the new structure")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
}

func TestWatcherStopsOnContext(t *testing.T) {
	f := newWatchFixture(t, watchPlain, watchOpts{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { f.w.Run(ctx, time.Hour, make(chan os.Signal)); close(done) }()
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after the context was cancelled")
	}
}

// Over any sequence of accepted and refused structures, after each Check the
// canonical path of every fixture row equals the one a handler built from
// scratch for the last accepted structure gives.
func TestWatcherSequenceMatchesFreshHandler(t *testing.T) {
	pool := []string{watchPlain, watchDated, "/%year%/%postname%/", "/%category%/%postname%/", "/%author%/%postname%/", watchBad, "/blog/%postname%/", ""}
	probe := []string{"/post-01/", "/post-13/"}
	canon := func(h http.Handler, path string) string {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Host = "example.test"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code == http.StatusMovedPermanently {
			return rec.Header().Get("Location")
		}
		return path + "=" + http.StatusText(rec.Code)
	}
	prop := func(seq []uint8) bool {
		f := newWatchFixture(t, watchPlain, watchOpts{})
		last := watchPlain
		for _, b := range seq {
			s := pool[int(b)%len(pool)]
			f.setOption("permalink_structure", s)
			_ = f.w.Check(context.Background())
			if _, err := routing.Parse(s, "", ""); err == nil {
				last = s
			}
			fresh := newWatchFixture(t, last, watchOpts{})
			for _, p := range probe {
				// Walk each row through its canonical URL under the last
				// accepted structure, then compare redirect targets.
				if got, want := canon(f.rel, p), canon(fresh.rel, p); got != want {
					t.Logf("after %q: %s = %q, fresh = %q", s, p, got, want)
					return false
				}
			}
		}
		return true
	}
	if err := quick.Check(prop, &quick.Config{MaxCount: 8, Rand: rand.New(rand.NewSource(27))}); err != nil {
		t.Error(err)
	}
}
