package main

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/roboweaver/grimoire/internal/auth"
	"github.com/roboweaver/grimoire/internal/config"
	"github.com/roboweaver/grimoire/internal/render"
	"github.com/roboweaver/grimoire/internal/routing"
	"github.com/roboweaver/grimoire/internal/sanitize"
)

// M26 task 8.3: a page's _wp_page_template reaches the theme through the real
// buildHandler. A page carrying templates/wide.php renders wide.tmpl.
func TestBuildHandlerPageTemplate(t *testing.T) {
	repos, dbCfg := newAssemblySQLite(t)
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := repos.DB().ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("seed sql %q: %v", q, err)
		}
	}
	p := dbCfg.TablePrefix
	exec(`INSERT INTO `+p+`users (ID, user_login, user_nicename, display_name) VALUES (?, ?, ?, ?)`, 1, "admin", "admin", "Admin")
	exec(`INSERT INTO `+p+`posts (ID, post_author, post_date, post_content, post_title, post_excerpt, post_status, post_name, post_type, comment_status) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		902, 1, "2024-03-01 00:00:00", "<p>wide page</p>", "Wide Page", "", "publish", "wide-page", "page", "closed")
	exec(`INSERT INTO `+p+`postmeta (post_id, meta_key, meta_value) VALUES (?, ?, ?)`, 902, "_wp_page_template", "templates/wide.php")

	themesDir := t.TempDir()
	if err := os.CopyFS(filepath.Join(themesDir, "default"), os.DirFS(filepath.Join("..", "..", "themes", "default"))); err != nil {
		t.Fatalf("copy theme: %v", err)
	}
	wide := `{{define "content"}}WIDE-TEMPLATE-MARKER{{end}}`
	if err := os.WriteFile(filepath.Join(themesDir, "default", "templates", "wide.tmpl"), []byte(wide), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		Theme:    "default",
		Database: dbCfg,
		Session:  config.SessionConfig{CookieName: "grimoire_session", TTLHours: 24},
		Media:    config.MediaConfig{UploadsDir: t.TempDir()},
		REST:     config.RESTConfig{PerPageMax: 100},
	}
	eng, err := render.Load(themesDir, cfg.Theme)
	if err != nil {
		t.Fatalf("render.Load: %v", err)
	}
	st, err := routing.Parse("", "", "")
	if err != nil {
		t.Fatalf("routing.Parse: %v", err)
	}
	h, _, err := buildHandler(serverDeps{
		Repos:      repos,
		Config:     cfg,
		Log:        slog.New(slog.NewTextHandler(testWriter{t}, nil)),
		Permalinks: st,
		Sessions: &auth.SessionManager{
			Users: repos.Users, Meta: repos.UserMeta, Sessions: repos.Sessions,
			TTL: cfg.Session.TTL(), Prefix: cfg.Database.TablePrefix,
		},
		ContentPolicy: sanitize.New(),
		Engine:        eng,
		ThemesDir:     themesDir,
	})
	if err != nil {
		t.Fatalf("buildHandler: %v", err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/wide-page", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "WIDE-TEMPLATE-MARKER") {
		t.Fatalf("GET /wide-page = %d, want 200 rendered through wide.tmpl; body: %.300s", rec.Code, rec.Body.String())
	}
}
