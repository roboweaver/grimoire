package main

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"log/slog"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/roboweaver/grimoire/internal/auth"
	"github.com/roboweaver/grimoire/internal/config"
	"github.com/roboweaver/grimoire/internal/content"
	"github.com/roboweaver/grimoire/internal/render"
	"github.com/roboweaver/grimoire/internal/routing"
	"github.com/roboweaver/grimoire/internal/sanitize"
)

// M28 task 1.4: buildHandler hands one ContentPipeline to the REST mapper (and
// the Server). serverDeps.Pipeline is the seam; nil means the default pipeline.
func TestBuildHandlerSharesPipeline(t *testing.T) {
	env := newCustomWriteHandler(t, false)
	rec := doJSON(t, env.Handler, &env.Admin, http.MethodPost, "/wp-json/wp/v2/posts",
		`{"title":"Piped","slug":"piped","status":"publish","content":"<p>m28-pipeline-token</p>"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create post: %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.ID == 0 {
		t.Fatalf("create body %s: %v", rec.Body.String(), err)
	}

	cfg := config.Config{
		Theme:    "default",
		Database: config.DatabaseConfig{TablePrefix: env.Prefix},
		Session:  config.SessionConfig{CookieName: "grimoire_session", TTLHours: 24},
		Media:    config.MediaConfig{UploadsDir: t.TempDir()},
		REST:     config.RESTConfig{PerPageMax: 100},
	}
	themesDir := filepath.Join("..", "..", "themes")
	eng, err := render.Load(themesDir, cfg.Theme)
	if err != nil {
		t.Fatalf("render.Load: %v", err)
	}
	st, err := routing.Parse("/%postname%/", "", "")
	if err != nil {
		t.Fatalf("routing.Parse: %v", err)
	}
	sm := &auth.SessionManager{Users: env.Repos.Users, Meta: env.Repos.UserMeta, Sessions: env.Repos.Sessions, TTL: cfg.Session.TTL(), Prefix: env.Prefix}
	stage := content.ContentStage{Name: "m28-test", Priority: content.StagePriorityShortcodes, Run: func(_ context.Context, s string) string {
		return strings.ReplaceAll(s, "m28-pipeline-token", "m28-stage-ran")
	}}
	h, _, err := buildHandler(serverDeps{
		Repos: env.Repos, Config: cfg, Log: slog.New(slog.NewTextHandler(testWriter{t}, nil)),
		Permalinks: st, Sessions: sm, ContentPolicy: sanitize.New(), Engine: eng, ThemesDir: themesDir,
		Pipeline: content.NewContentPipeline().With(stage),
	})
	if err != nil {
		t.Fatalf("buildHandler: %v", err)
	}
	got := doJSON(t, h, nil, http.MethodGet, "/wp-json/wp/v2/posts/"+strconv.FormatInt(created.ID, 10), "")
	if got.Code != http.StatusOK {
		t.Fatalf("GET post: %d %s", got.Code, got.Body.String())
	}
	var post struct {
		Content struct {
			Rendered string `json:"rendered"`
		} `json:"content"`
	}
	if err := json.Unmarshal(got.Body.Bytes(), &post); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !strings.Contains(post.Content.Rendered, "m28-stage-ran") {
		t.Fatalf("content.rendered = %q, want the pipeline stage applied", post.Content.Rendered)
	}
}

// M28 task 4.3: buildHandler serves the site feeds, so a handler no assembly
// path wires fails here and not in production.
func TestBuildHandlerSiteFeed(t *testing.T) {
	env := newCustomWriteHandler(t, false)
	for _, body := range []string{
		`{"title":"Feed Visible","slug":"feed-visible","status":"publish","content":"<p>m28-feed-visible-body</p>"}`,
		`{"title":"Feed Draft","slug":"feed-draft","status":"draft","content":"<p>m28-feed-draft-body</p>"}`,
	} {
		if rec := doJSON(t, env.Handler, &env.Admin, http.MethodPost, "/wp-json/wp/v2/posts", body); rec.Code != http.StatusCreated {
			t.Fatalf("create post: %d %s", rec.Code, rec.Body.String())
		}
	}

	rss := doJSON(t, env.Handler, nil, http.MethodGet, "/feed/", "")
	if rss.Code != http.StatusOK || rss.Header().Get("Content-Type") != "application/rss+xml; charset=UTF-8" {
		t.Fatalf("GET /feed/ = %d %q, want 200 RSS; body %.200s", rss.Code, rss.Header().Get("Content-Type"), rss.Body.String())
	}
	var doc struct {
		Items []struct {
			Title string `xml:"title"`
			Link  string `xml:"link"`
		} `xml:"channel>item"`
	}
	if err := xml.Unmarshal(rss.Body.Bytes(), &doc); err != nil {
		t.Fatalf("RSS is not well-formed: %v", err)
	}
	if len(doc.Items) != 1 || doc.Items[0].Title != "Feed Visible" {
		t.Errorf("RSS items = %+v, want only the published post", doc.Items)
	}
	if body := rss.Body.String(); strings.Contains(body, "Feed Draft") || strings.Contains(body, "m28-feed-draft-body") {
		t.Error("RSS lists a draft")
	}

	atom := doJSON(t, env.Handler, nil, http.MethodGet, "/feed/atom/", "")
	if atom.Code != http.StatusOK || atom.Header().Get("Content-Type") != "application/atom+xml; charset=UTF-8" {
		t.Fatalf("GET /feed/atom/ = %d %q, want 200 Atom", atom.Code, atom.Header().Get("Content-Type"))
	}
	if err := xml.Unmarshal(atom.Body.Bytes(), new(struct{ XMLName xml.Name })); err != nil {
		t.Errorf("Atom is not well-formed: %v", err)
	}
	if q := doJSON(t, env.Handler, nil, http.MethodGet, "/?feed=rss2", ""); q.Code != http.StatusOK || q.Body.String() != rss.Body.String() {
		t.Errorf("GET /?feed=rss2 = %d, want the same feed as /feed/", q.Code)
	}
	if rec := doJSON(t, env.Handler, nil, http.MethodGet, "/feed/rss/", ""); rec.Code != http.StatusNotFound {
		t.Errorf("GET /feed/rss/ = %d, want 404", rec.Code)
	}
	if rec := doJSON(t, env.Handler, nil, http.MethodGet, "/robots.txt", ""); rec.Code != http.StatusNotFound || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") {
		t.Errorf("GET /robots.txt = %d %q, want the theme 404 (PR 3 serves it)", rec.Code, rec.Header().Get("Content-Type"))
	}
}

// The permalink watcher swaps a Rebuilt copy of the Server into the
// Reloadable; the feed routes and item links must follow.
func TestFeedFollowsPermalinkReload(t *testing.T) {
	f := newWatchFixture(t, watchPlain, watchOpts{})
	firstLink := func() string {
		t.Helper()
		rec := f.get("/feed/")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /feed/ = %d, want 200", rec.Code)
		}
		var doc struct {
			Links []string `xml:"channel>item>link"`
		}
		if err := xml.Unmarshal(rec.Body.Bytes(), &doc); err != nil || len(doc.Links) == 0 {
			t.Fatalf("decode feed: %v (%d items)", err, len(doc.Links))
		}
		return doc.Links[0]
	}
	before := firstLink()
	if !strings.HasPrefix(before, "http://example.test/post-") || strings.Contains(before, "/2024/") {
		t.Fatalf("link before reload = %q, want a plain postname URL", before)
	}
	f.setOption("permalink_structure", watchDated)
	f.check()
	after := firstLink()
	if !strings.Contains(after, "/2024/") {
		t.Errorf("link after reload = %q, want the dated structure", after)
	}
	f.wantServes("/feed/atom/")
	f.wantServes("/feed/")
}
