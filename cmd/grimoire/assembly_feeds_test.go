package main

import (
	"context"
	"encoding/json"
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
