package main

import (
	"context"
	"crypto/md5" //nolint:gosec // WordPress COOKIEHASH is md5(siteurl)
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/roboweaver/grimoire/internal/auth"
	"github.com/roboweaver/grimoire/internal/config"
	"github.com/roboweaver/grimoire/internal/render"
	"github.com/roboweaver/grimoire/internal/routing"
	"github.com/roboweaver/grimoire/internal/sanitize"
)

// M26 task 3.3: password protection through the real buildHandler. A protected
// post's body is absent over HTTP and over REST, and present once the postpass
// cookie issued by POST /wp-login.php?action=postpass comes back.
func TestBuildHandlerPostPass(t *testing.T) {
	const (
		siteURL = "https://example.test"
		id      = 901
		marker  = "WIRINGLEAK-BODY"
	)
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
	exec(`INSERT INTO `+p+`options (option_name, option_value, autoload) VALUES (?, ?, ?)`, "siteurl", siteURL, "yes")
	exec(`INSERT INTO `+p+`posts (ID, post_author, post_date, post_content, post_title, post_excerpt, post_status, post_name, post_type, comment_status, post_password) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, 1, "2024-03-01 00:00:00", "<p>"+marker+"</p>", "Wired Locked", "", "publish", "wired-locked", "post", "open", "secret")

	cfg := config.Config{
		Theme:    "default",
		Database: dbCfg,
		Session:  config.SessionConfig{CookieName: "grimoire_session", TTLHours: 24},
		Media:    config.MediaConfig{UploadsDir: t.TempDir()},
		REST:     config.RESTConfig{PerPageMax: 100},
	}
	themesDir := filepath.Join("..", "..", "themes")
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
	do := func(req *http.Request) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	locked := do(httptest.NewRequest(http.MethodGet, "/wired-locked", nil))
	if locked.Code != http.StatusOK || strings.Contains(locked.Body.String(), marker) || !strings.Contains(locked.Body.String(), `name="post_password"`) {
		t.Fatalf("GET /wired-locked = %d; want 200 with the form and no body", locked.Code)
	}

	rest := do(httptest.NewRequest(http.MethodGet, "/wp-json/wp/v2/posts/901", nil))
	var item struct {
		Content struct {
			Rendered  string `json:"rendered"`
			Protected bool   `json:"protected"`
		} `json:"content"`
		Excerpt struct {
			Rendered string `json:"rendered"`
		} `json:"excerpt"`
	}
	if err := json.Unmarshal(rest.Body.Bytes(), &item); err != nil || rest.Code != http.StatusOK {
		t.Fatalf("GET posts/901 = %d (%v): %.200s", rest.Code, err, rest.Body.String())
	}
	if item.Content.Rendered != "" || item.Excerpt.Rendered != "" || !item.Content.Protected {
		t.Errorf("REST item = %+v, want blank rendered and protected true", item)
	}

	form := url.Values{"post_password": {"secret"}, "redirect_to": {"/wired-locked"}}
	post := httptest.NewRequest(http.MethodPost, "/wp-login.php?action=postpass", strings.NewReader(form.Encode()))
	post.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	sub := do(post)
	if sub.Code != http.StatusFound || sub.Header().Get("Location") != "/wired-locked" {
		t.Fatalf("postpass = %d Location %q", sub.Code, sub.Header().Get("Location"))
	}
	sum := md5.Sum([]byte(siteURL)) //nolint:gosec // WordPress COOKIEHASH
	wantName := "wp-postpass_" + hex.EncodeToString(sum[:])
	var cookie *http.Cookie
	for _, c := range sub.Result().Cookies() {
		if c.Name == wantName {
			cookie = c
		}
	}
	if cookie == nil {
		t.Fatalf("postpass set no %s cookie: %v", wantName, sub.Header().Values("Set-Cookie"))
	}
	req := httptest.NewRequest(http.MethodGet, "/wired-locked", nil)
	req.AddCookie(cookie)
	if body := do(req).Body.String(); !strings.Contains(body, marker) {
		t.Errorf("GET /wired-locked with the postpass cookie does not show the body")
	}
}
