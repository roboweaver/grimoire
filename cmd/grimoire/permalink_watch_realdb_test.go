package main

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/roboweaver/grimoire/internal/auth"
	"github.com/roboweaver/grimoire/internal/config"
	"github.com/roboweaver/grimoire/internal/content"
	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/roboweaver/grimoire/internal/render"
	"github.com/roboweaver/grimoire/internal/routing"
	"github.com/roboweaver/grimoire/internal/sanitize"
	"github.com/roboweaver/grimoire/internal/storage"
	"github.com/roboweaver/grimoire/internal/web"
)

// overlayOptions presents chosen option values in front of a real option
// repository, so the watcher sees other structures while the database rows are
// never written.
type overlayOptions struct {
	inner domain.OptionRepository
	set   map[string]string
}

func (o overlayOptions) Get(ctx context.Context, name string) (string, error) {
	if v, ok := o.set[name]; ok {
		return v, nil
	}
	return o.inner.Get(ctx, name)
}

// TestM27ReloadRealDB is a READ-ONLY check of the permalink reload against a
// real WordPress database (M27 task 14.1). It lives in package main, not
// test/e2e, because the watcher is not importable. It uses
// GRIMOIRE_TEST_WP_DSN and GRIMOIRE_TEST_WP_PREFIX and skips without the DSN.
//
// The server is built with the site's own structure. An in-memory overlay on
// the option repository then presents three other structures to the watcher: for
// each, up to 25 published posts must answer 200 at their canonical path (built
// independently from routing, with the enricher) and the old path must not
// answer 200. Finally the overlay returns to the site's own value and the
// original URLs serve again. The real options rows are never written.
func TestM27ReloadRealDB(t *testing.T) {
	dsn := os.Getenv("GRIMOIRE_TEST_WP_DSN")
	if dsn == "" {
		t.Skip("set GRIMOIRE_TEST_WP_DSN to run the real WordPress M27 reload check")
	}
	prefix := os.Getenv("GRIMOIRE_TEST_WP_PREFIX")
	if prefix == "" {
		prefix = "accuweaver"
	}
	if !regexp.MustCompile(`^[A-Za-z0-9_]+$`).MatchString(prefix) {
		t.Fatalf("GRIMOIRE_TEST_WP_PREFIX=%q is not a plain table prefix", prefix)
	}
	ctx := context.Background()
	dbCfg := config.DatabaseConfig{Vendor: "mysql", DSN: dsn, TablePrefix: prefix}
	repos, err := storage.New(dbCfg)
	if err != nil {
		t.Fatalf("storage.New: %v", err)
	}
	t.Cleanup(func() { _ = repos.Close() })

	realOpts := content.NewOptionService(repos.Options)
	startKey, err := readPermalinkKey(ctx, realOpts)
	if err != nil {
		t.Fatalf("read options: %v", err)
	}
	st, err := routing.Parse(startKey.structure, startKey.categoryBase, startKey.tagBase)
	if err != nil {
		t.Skipf("the site's own permalink_structure %q is not servable: %v", startKey.structure, err)
	}
	cfg := config.Config{
		Theme:    "default",
		Database: dbCfg,
		Session:  config.SessionConfig{CookieName: "grimoire_session", TTLHours: 24},
		Media:    config.MediaConfig{UploadsDir: t.TempDir()},
		REST:     config.RESTConfig{PerPageMax: 100},
		// config.Load defaults admin.path; the legacy /admin would shadow an
		// %author% structure for the nicename "admin".
		Admin: config.AdminConfig{Path: config.DefaultAdminPath},
	}
	themesDir := filepath.Join("..", "..", "themes")
	eng, err := render.Load(themesDir, cfg.Theme)
	if err != nil {
		t.Fatalf("render.Load: %v", err)
	}
	deps := serverDeps{
		Repos: repos, Config: cfg, Log: slog.New(slog.NewTextHandler(testWriter{t}, nil)),
		Permalinks: st,
		Sessions: &auth.SessionManager{
			Users: repos.Users, Meta: repos.UserMeta, Sessions: repos.Sessions,
			TTL: cfg.Session.TTL(), Prefix: dbCfg.TablePrefix,
		},
		ContentPolicy: sanitize.New(), Engine: eng, ThemesDir: themesDir,
	}
	srv, _, err := buildServer(deps)
	if err != nil {
		t.Fatalf("buildServer: %v", err)
	}
	rel := web.NewReloadable(srv.Routes())
	w := newPermalinkWatcher(deps, srv, rel, startKey)
	overlay := overlayOptions{inner: repos.Options, set: map[string]string{}}
	w.opts = content.NewOptionService(overlay)

	posts, err := repos.Posts.RecentPosts(ctx, 5000, 0)
	if err != nil {
		t.Fatalf("RecentPosts: %v (a MySQL DSN needs parseTime=true)", err)
	}
	enricher := content.NewPostPathEnricher(repos.PostTerms, repos.TermReader, repos.Users, realOpts)
	safe := regexp.MustCompile(`^[a-z0-9-]+$`)
	get := func(path string) int {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Host = "example.test"
		rec := httptest.NewRecorder()
		rel.ServeHTTP(rec, req)
		return rec.Code
	}
	// canonicals builds each sampled post's path under structure, independently
	// of the watcher.
	canonicals := func(structure string) []string {
		cs, err := routing.Parse(structure, startKey.categoryBase, startKey.tagBase)
		if err != nil {
			t.Fatalf("routing.Parse(%q): %v", structure, err)
		}
		var out []string
		for _, p := range posts {
			if p.Type != "post" || p.Password != "" || !safe.MatchString(p.Slug) || len(out) >= 25 {
				continue
			}
			if err := enricher.Enrich(ctx, cs, &p); err != nil {
				t.Fatalf("Enrich(post %d): %v", p.ID, err)
			}
			out = append(out, cs.Canonical(p))
		}
		return out
	}
	assertServes := func(structure string) {
		t.Helper()
		paths := canonicals(structure)
		for _, path := range paths {
			if code := get(path); code != http.StatusOK {
				t.Errorf("under %q: GET %s = %d, want 200", structure, path, code)
			}
		}
		t.Logf("under %q: %d posts serve at their canonical path", structure, len(paths))
	}

	assertServes(startKey.structure)
	original := canonicals(startKey.structure)
	for _, other := range []string{
		"/%year%/%monthnum%/%day%/%postname%/",
		"/%category%/%postname%/",
		"/%author%/%postname%/",
	} {
		if other == startKey.structure {
			continue
		}
		overlay.set["permalink_structure"] = other
		if err := w.Check(ctx); err != nil {
			t.Fatalf("Check(%q): %v", other, err)
		}
		assertServes(other)
		for _, old := range original {
			if old != "" && get(old) == http.StatusOK {
				t.Errorf("under %q: the previous path %s still answers 200", other, old)
			}
		}
	}
	delete(overlay.set, "permalink_structure")
	if err := w.Check(ctx); err != nil {
		t.Fatalf("Check(original): %v", err)
	}
	assertServes(startKey.structure)
}
