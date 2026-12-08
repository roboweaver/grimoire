package web_test

import (
	"context"
	"crypto/md5" //nolint:gosec // WordPress COOKIEHASH is md5(siteurl)
	cryptotls "crypto/tls"
	"database/sql"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/roboweaver/grimoire/internal/auth"
	"github.com/roboweaver/grimoire/internal/auth/phpass"
	"github.com/roboweaver/grimoire/internal/config"
	"github.com/roboweaver/grimoire/internal/content"
	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/roboweaver/grimoire/internal/render"
	"github.com/roboweaver/grimoire/internal/routing"
	"github.com/roboweaver/grimoire/internal/sanitize"
	"github.com/roboweaver/grimoire/internal/storage"
	"github.com/roboweaver/grimoire/internal/storage/migrate"
	"github.com/roboweaver/grimoire/internal/storage/rebind"
	"github.com/roboweaver/grimoire/internal/storage/storagetest"
	"github.com/roboweaver/grimoire/internal/web"
)

// Task 1.1 — proof of the password-protection disclosure (M26 PR 1). A
// published post with a non-empty post_password must not serve its body to an
// anonymous caller. Written RED first: before the gate lands, every assertion
// below fails because the body is served.

const (
	protectedID     = 401
	protectedSlug   = "protected-post"
	protectedMarker = "LEAKMARKER-BODY"
	// protectedWords are body words that appear nowhere else in the fixtures,
	// so their presence in a response can only come from the protected body.
	protectedWords = "zanzibar quokkaquux frobnicate"
)

// seedProtectedPost inserts a published post with post_password 'secret', the
// marker body and no manual excerpt, filed under the "news" category (term
// taxonomy 20) and the "golang" tag (23) so the archives list it.
func seedProtectedPost(ctx context.Context, db *sql.DB, vendor, prefix string) error {
	q := `INSERT INTO ` + prefix + `posts (` + rebind.Ident(vendor, "ID") +
		`, post_author, post_date, post_content, post_title, post_excerpt, post_status, post_name, post_type, comment_status, post_password) ` +
		`VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	if _, err := db.ExecContext(ctx, rebind.Rebind(vendor, q),
		protectedID, 1, "2024-02-01 00:00:00",
		"<p>"+protectedMarker+" "+protectedWords+"</p>", "Locked Post", "",
		"publish", protectedSlug, "post", "open", "secret"); err != nil {
		return err
	}
	// Filed under the "news" category (20) and the "golang" tag (23).
	for _, tt := range []int{20, 23} {
		if _, err := db.ExecContext(ctx, rebind.Rebind(vendor,
			`INSERT INTO `+prefix+`term_relationships (object_id, term_taxonomy_id, term_order) VALUES (?, ?, ?)`),
			protectedID, tt, 0); err != nil {
			return err
		}
	}
	return nil
}

func TestPostPassLeakPublic(t *testing.T) {
	h := newTestServerSeeded(t, "", seedProtectedPost)
	for _, path := range []string{"/" + protectedSlug, "/", "/category/news"} {
		t.Run(path, func(t *testing.T) {
			rec := get(t, h, path)
			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s = %d, want 200 (setup error, not the disclosure)", path, rec.Code)
			}
			body := rec.Body.String()
			if !strings.Contains(body, "Locked Post") {
				t.Fatalf("GET %s does not show the protected post at all (setup error); body: %.300s", path, body)
			}
			for _, leak := range append([]string{protectedMarker}, strings.Fields(protectedWords)...) {
				if strings.Contains(body, leak) {
					t.Errorf("GET %s discloses protected body text %q to an anonymous caller", path, leak)
				}
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Phase 3 — the public gate and the postpass flow (task 3.1).

const (
	ppSiteURL   = "https://example.test"
	ppPageID    = 411
	ppParentID  = 410
	ppPageSlug  = "secret-guide"
	ppExcerpt   = "There is no excerpt because this is a protected post."
	ppPageMark  = "LEAKMARKER-PAGE"
	ppCookieAge = 10 * 24 * time.Hour
)

// ppCookieName is WordPress's postpass cookie name for ppSiteURL.
func ppCookieName() string {
	sum := md5.Sum([]byte(ppSiteURL))
	return "wp-postpass_" + hex.EncodeToString(sum[:])
}

func execSeed(ctx context.Context, db *sql.DB, vendor, q string, args ...any) error {
	_, err := db.ExecContext(ctx, rebind.Rebind(vendor, q), args...)
	return err
}

// seedPostPassSite seeds the protected post, the siteurl option, and a
// protected child page under a public parent page.
func seedPostPassSite(ctx context.Context, db *sql.DB, vendor, prefix string) error {
	if err := seedProtectedPost(ctx, db, vendor, prefix); err != nil {
		return err
	}
	if err := execSeed(ctx, db, vendor,
		`INSERT INTO `+prefix+`options (option_name, option_value, autoload) VALUES (?, ?, ?)`, "siteurl", ppSiteURL, "yes"); err != nil {
		return err
	}
	ins := `INSERT INTO ` + prefix + `posts (` + rebind.Ident(vendor, "ID") +
		`, post_author, post_date, post_content, post_title, post_excerpt, post_status, post_name, post_type, comment_status, post_parent, post_password) ` +
		`VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	if err := execSeed(ctx, db, vendor, ins, ppParentID, 1, "2024-02-03 00:00:00", "<p>docs home</p>", "Docs", "", "publish", "docs", "page", "closed", 0, ""); err != nil {
		return err
	}
	return execSeed(ctx, db, vendor, ins, ppPageID, 1, "2024-02-04 00:00:00",
		"<p>"+ppPageMark+" "+protectedWords+"</p>", "Secret Guide", "", "publish", ppPageSlug, "page", "closed", ppParentID, "secret")
}

// newPostPassServer is newTestServerSeeded plus the pieces the gate touches:
// the comment service (so a locked single could set the comment CSRF cookie),
// the nav menu, and a session backend. structure "" is the plain structure.
func newPostPassServer(t *testing.T, structure string, fake *fakeSessions, secure bool) http.Handler {
	t.Helper()
	ctx := context.Background()
	cfg := config.DatabaseConfig{Vendor: "sqlite", DSN: filepath.Join(t.TempDir(), "grimoire.db"), TablePrefix: "wp_"}
	repos, err := storage.New(cfg)
	if err != nil {
		t.Fatalf("storage.New: %v", err)
	}
	t.Cleanup(func() { repos.Close() })
	migFS, err := storage.MigrationsFS(cfg.Vendor)
	if err != nil {
		t.Fatalf("MigrationsFS: %v", err)
	}
	if _, err := migrate.Apply(ctx, repos.DB(), migFS, cfg.Vendor, cfg.TablePrefix); err != nil {
		t.Fatalf("migrate.Apply: %v", err)
	}
	if err := storagetest.SeedFixtures(ctx, repos.DB(), cfg.Vendor, cfg.TablePrefix); err != nil {
		t.Fatalf("SeedFixtures: %v", err)
	}
	if err := seedPostPassSite(ctx, repos.DB(), cfg.Vendor, cfg.TablePrefix); err != nil {
		t.Fatalf("seed: %v", err)
	}
	eng, err := render.Load(filepath.Join("..", "..", "themes"), "default")
	if err != nil {
		t.Fatalf("render.Load: %v", err)
	}
	st, err := routing.Parse(structure, "", "")
	if err != nil {
		t.Fatalf("routing.Parse(%q): %v", structure, err)
	}
	comments := content.NewCommentService(repos.Comments, repos.CommentWriter, repos.CommentMeta, repos.PostWriter, content.NewBasicCommentSpamFilter(content.BasicCommentSpamFilterConfig{}), sanitize.New())
	menus := content.NewNavMenuService(repos.NavMenus, "default")
	srv := web.NewServer(
		content.NewPostService(repos.Posts).WithCounter(repos.PostCounter).WithAuthors(repos.Users),
		content.NewTermService(repos.Terms, repos.Posts).WithHierarchy(repos.TermReader),
		content.NewOptionService(repos.Options),
		eng,
		nil,
	).WithPermalinks(st).WithPages(content.NewPageService(repos.PageReader, repos.Posts)).WithContentFeatures(comments, nil, menus)
	if fake != nil {
		srv = srv.WithAuth(fake, web.AuthConfig{Secure: secure})
	}
	return srv.Routes()
}

func ppGet(h http.Handler, path string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func ppLeaks(body string) []string {
	var out []string
	for _, leak := range append([]string{protectedMarker, ppPageMark}, strings.Fields(protectedWords)...) {
		if strings.Contains(body, leak) {
			out = append(out, leak)
		}
	}
	return out
}

func ppCookie(t *testing.T, password string) *http.Cookie {
	t.Helper()
	v, err := phpass.Hash(password)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Cookie{Name: ppCookieName(), Value: v}
}

func TestPostPassLocked(t *testing.T) {
	h := newPostPassServer(t, "", nil, false)

	t.Run("single", func(t *testing.T) {
		rec := ppGet(h, "/"+protectedSlug)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d", rec.Code)
		}
		body := rec.Body.String()
		if l := ppLeaks(body); len(l) > 0 {
			t.Errorf("single discloses %v", l)
		}
		for _, want := range []string{
			`name="post_password"`,
			`id="pwbox-401"`,
			`name="redirect_to" value="/protected-post"`,
			`action="/wp-login.php?action=postpass"`,
			"Protected: Locked Post",
		} {
			if !strings.Contains(body, want) {
				t.Errorf("single lacks %q", want)
			}
		}
		if strings.Contains(body, `id="comments"`) || strings.Contains(body, "comment_csrf_token") {
			t.Errorf("locked single renders the comment section")
		}
		if sc := rec.Header().Values("Set-Cookie"); len(sc) != 0 {
			t.Errorf("locked single sets cookies: %v", sc)
		}
		if strings.Contains(body, `role="alert"`) {
			t.Errorf("a first visit shows the invalid-password alert")
		}
	})

	for _, path := range []string{"/", "/category/news", "/?m=202402", "/docs"} {
		t.Run("list "+path, func(t *testing.T) {
			rec := ppGet(h, path)
			if path == "/docs" {
				// the public parent has no protected content; its child is
				// checked by the nested page subtest.
				return
			}
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d", rec.Code)
			}
			body := rec.Body.String()
			if l := ppLeaks(body); len(l) > 0 {
				t.Errorf("%s discloses %v", path, l)
			}
			if !strings.Contains(body, ppExcerpt) {
				t.Errorf("%s card lacks the protected excerpt text", path)
			}
			if !strings.Contains(body, "Protected: Locked Post") {
				t.Errorf("%s card lacks the Protected: title prefix", path)
			}
		})
	}

	t.Run("nested page", func(t *testing.T) {
		hs := newPostPassServer(t, "/%postname%/", nil, false)
		rec := ppGet(hs, "/docs/"+ppPageSlug+"/")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d", rec.Code)
		}
		body := rec.Body.String()
		if l := ppLeaks(body); len(l) > 0 {
			t.Errorf("nested page discloses %v", l)
		}
		if !strings.Contains(body, `name="post_password"`) || !strings.Contains(body, "Protected: Secret Guide") {
			t.Errorf("nested page lacks the form or title prefix")
		}
	})
}

// TestPostPassNoOtherRouteLeaks walks every public route that can list or show
// the protected post, on a structured site, and asserts none discloses it.
func TestPostPassNoOtherRouteLeaks(t *testing.T) {
	h := newPostPassServer(t, "/%postname%/", nil, false)
	paths := []string{
		"/", "/protected-post/", "/category/news/", "/tag/golang/", "/author/admin/",
		"/2024/", "/2024/02/", "/2024/02/01/", "/?m=2024", "/?m=202402", "/?m=20240201",
		"/docs/secret-guide/", "/category/news/page/2/", "/page/2/",
	}
	for _, path := range paths {
		t.Run(path, func(t *testing.T) {
			rec := ppGet(h, path)
			if l := ppLeaks(rec.Body.String()); len(l) > 0 {
				t.Errorf("GET %s (status %d) discloses %v", path, rec.Code, l)
			}
		})
	}
	// Archives must still list the post: a protected row stays in lists (Open question 8).
	for _, path := range []string{"/category/news/", "/tag/golang/", "/author/admin/", "/2024/02/"} {
		if !strings.Contains(ppGet(h, path).Body.String(), "Locked Post") {
			t.Errorf("GET %s no longer lists the protected post", path)
		}
	}
}

// TestPostPassCustomTypeLocked covers a registered custom post type item on the
// rcpEnv wiring.
func TestPostPassCustomTypeLocked(t *testing.T) {
	e := newRCPEnv(t)
	if _, err := e.repos.DB().ExecContext(context.Background(),
		"UPDATE "+e.cfg.TablePrefix+"posts SET post_password = 'secret', post_content = ?, post_excerpt = '' WHERE "+rebind.Ident("sqlite", "ID")+" = ?",
		"<p>"+protectedMarker+" "+protectedWords+"</p>", e.dune); err != nil {
		t.Fatal(err)
	}
	h := e.handler(t, true)
	for _, path := range []string{"/book/dune/"} {
		rec := ppGet(h, path)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d", path, rec.Code)
		}
		if l := ppLeaks(rec.Body.String()); len(l) > 0 {
			t.Errorf("GET %s discloses %v", path, l)
		}
	}
	if !strings.Contains(ppGet(h, "/book/dune/").Body.String(), `name="post_password"`) {
		t.Errorf("custom type item lacks the password form")
	}
}

func TestPostPassCookie(t *testing.T) {
	h := newPostPassServer(t, "", nil, false)
	other, _ := phpass.Hash("not-the-password")
	wpStyleHash := ppCookie(t, "secret").Value
	cases := []struct {
		name    string
		cookie  *http.Cookie
		open    bool
		invalid bool
	}{
		{"valid hash", ppCookie(t, "secret"), true, false},
		{"hash of another password", &http.Cookie{Name: ppCookieName(), Value: other}, false, true},
		{"no $P$B prefix ($H$ form of the right password)", nil, false, true},
		{"empty value", &http.Cookie{Name: ppCookieName(), Value: ""}, false, true},
		{"garbage", &http.Cookie{Name: ppCookieName(), Value: "garbage"}, false, true},
		{"plain password", &http.Cookie{Name: ppCookieName(), Value: "secret"}, false, true},
		{"URL-encoded value, as WordPress sends it", &http.Cookie{Name: ppCookieName(), Value: url.QueryEscape(wpStyleHash)}, true, false},
		{"cookie under another name", &http.Cookie{Name: "wp-postpass_other", Value: "x"}, false, false},
	}
	// A phpass hash with the $H$ id and the right password still must not unlock.
	hh, _ := phpass.Hash("secret")
	cases[2].cookie = &http.Cookie{Name: ppCookieName(), Value: "$H$" + hh[3:]}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := ppGet(h, "/"+protectedSlug, tc.cookie).Body.String()
			if got := strings.Contains(body, protectedMarker); got != tc.open {
				t.Errorf("body shown = %v, want %v", got, tc.open)
			}
			if got := strings.Contains(body, `role="alert"`) && strings.Contains(body, "Invalid password."); got != tc.invalid {
				t.Errorf("invalid-password alert = %v, want %v", got, tc.invalid)
			}
			if tc.open && strings.Contains(body, `name="post_password"`) {
				t.Errorf("unlocked single still shows the form")
			}
		})
	}
	t.Run("unlocked list shows the excerpt", func(t *testing.T) {
		body := ppGet(h, "/", ppCookie(t, "secret")).Body.String()
		if !strings.Contains(body, protectedMarker) || strings.Contains(body, ppExcerpt) {
			t.Errorf("a visitor with a valid cookie should see the derived excerpt, not the protected text")
		}
	})
}

func TestPostPassEditorNotBypassed(t *testing.T) {
	fake := &fakeSessions{
		authPrincipal: auth.Principal{UserID: 1, Login: "admin", Roles: []string{auth.RoleAdministrator}, Caps: auth.CapabilitiesForRoles(auth.RoleAdministrator)},
		authSession:   domain.Session{ID: "s1", UserID: 1, CSRFToken: "tok"},
	}
	h := newPostPassServer(t, "", fake, false)
	rec := ppGet(h, "/"+protectedSlug, &http.Cookie{Name: "grimoire_session", Value: "anything"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if l := ppLeaks(rec.Body.String()); len(l) > 0 {
		t.Errorf("an editor session without the cookie sees %v; the web gate has no capability bypass", l)
	}
	if !strings.Contains(rec.Body.String(), `name="post_password"`) {
		t.Errorf("editor without the cookie does not get the form")
	}
}

func ppSubmit(h http.Handler, target, form string, tls bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(form))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if tls {
		req.TLS = &cryptotls.ConnectionState{}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func ppFindCookie(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func TestPostPassSubmit(t *testing.T) {
	h := newPostPassServer(t, "", nil, false)
	post := "/wp-login.php?action=postpass"

	t.Run("sets the cookie and redirects", func(t *testing.T) {
		rec := ppSubmit(h, post, url.Values{"post_password": {"secret"}, "redirect_to": {"/protected-post"}}.Encode(), false)
		if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/protected-post" {
			t.Fatalf("response = %d Location %q", rec.Code, rec.Header().Get("Location"))
		}
		c := ppFindCookie(rec, ppCookieName())
		if c == nil {
			t.Fatalf("no %s cookie; Set-Cookie: %v", ppCookieName(), rec.Header().Values("Set-Cookie"))
		}
		if c.Path != "/" || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Secure {
			t.Errorf("attributes = Path %q HttpOnly %v SameSite %v Secure %v", c.Path, c.HttpOnly, c.SameSite, c.Secure)
		}
		if c.MaxAge != int(ppCookieAge.Seconds()) {
			t.Errorf("Max-Age = %d, want %d", c.MaxAge, int(ppCookieAge.Seconds()))
		}
		if d := time.Until(c.Expires); d < ppCookieAge-time.Minute || d > ppCookieAge+time.Minute {
			t.Errorf("expires in %v, want about 10 days", d)
		}
		if len(c.Value) != 34 || !strings.HasPrefix(c.Value, "$P$B") || !phpass.Verify("secret", c.Value) {
			t.Errorf("cookie value is not a $P$B hash of the submitted password")
		}
		// The issued cookie unlocks the post.
		if !strings.Contains(ppGet(h, "/protected-post", c).Body.String(), protectedMarker) {
			t.Errorf("the issued cookie does not unlock the post")
		}
	})
	t.Run("Secure on HTTPS", func(t *testing.T) {
		rec := ppSubmit(h, post, "post_password=secret&redirect_to=/", true)
		if c := ppFindCookie(rec, ppCookieName()); c == nil || !c.Secure {
			t.Errorf("cookie over TLS = %+v, want Secure", c)
		}
	})
	t.Run("no post_password sets no cookie", func(t *testing.T) {
		rec := ppSubmit(h, post, "redirect_to=/protected-post", false)
		if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/protected-post" {
			t.Fatalf("response = %d Location %q", rec.Code, rec.Header().Get("Location"))
		}
		if sc := rec.Header().Values("Set-Cookie"); len(sc) != 0 {
			t.Errorf("Set-Cookie = %v", sc)
		}
	})
	for _, bad := range []string{"//evil.test", "http://evil.test", `/\evil.test`, "javascript:x", "/ok\r\nSet-Cookie: x=y", "", "https://evil.test/a"} {
		t.Run("redirect_to "+bad, func(t *testing.T) {
			rec := ppSubmit(h, post, url.Values{"post_password": {"secret"}, "redirect_to": {bad}}.Encode(), false)
			if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/" {
				t.Errorf("Location = %q (status %d), want /", rec.Header().Get("Location"), rec.Code)
			}
			if rec.Header().Get("Set-Cookie") == "" {
				t.Errorf("cookie not set for a rewritten redirect")
			}
		})
	}
	for name, target := range map[string]string{"login action": "/wp-login.php?action=login", "no action": "/wp-login.php", "other action": "/wp-login.php?action=register"} {
		t.Run(name+" is 404", func(t *testing.T) {
			rec := ppSubmit(h, target, "post_password=secret&redirect_to=/", false)
			if rec.Code != http.StatusNotFound {
				t.Errorf("status = %d, want 404", rec.Code)
			}
			if rec.Header().Get("Set-Cookie") != "" {
				t.Errorf("a non-postpass action set a cookie")
			}
		})
	}
	t.Run("GET stays 404", func(t *testing.T) {
		if rec := ppGet(h, "/wp-login.php?action=postpass"); rec.Code != http.StatusNotFound {
			t.Errorf("GET /wp-login.php = %d, want 404", rec.Code)
		}
	})
}

var formNameRE = regexp.MustCompile(`name="([^"]+)"`)

// TestPostPassFormMatchesCapture compares the structure of the theme's form with
// the form WordPress 7.1.5 renders (testdata/wp/postpass_form.html): the same
// method, the same action path and query, and the same field names.
func TestPostPassFormMatchesCapture(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "wp", "postpass_form.html"))
	if err != nil {
		t.Fatal(err)
	}
	names := func(s string) []string {
		var out []string
		for _, m := range formNameRE.FindAllStringSubmatch(s, -1) {
			out = append(out, m[1])
		}
		sort.Strings(out)
		return out
	}
	want := names(string(raw))
	h := newPostPassServer(t, "", nil, false)
	body := ppGet(h, "/"+protectedSlug).Body.String()
	start := strings.Index(body, `<form action="/wp-login.php`)
	end := strings.Index(body[start:], "</form>")
	if start < 0 || end < 0 {
		t.Fatalf("no password form in the locked single")
	}
	form := body[start : start+end]
	if got := names(form); !slices.Equal(got, want) {
		t.Errorf("form field names = %v, WordPress renders %v", got, want)
	}
	for _, need := range []string{`method="post"`, `type="password"`, "required"} {
		if !strings.Contains(form, need) || !strings.Contains(string(raw), need) {
			t.Errorf("form or capture lacks %q", need)
		}
	}
	if !strings.Contains(form, `action="/wp-login.php?action=postpass"`) {
		t.Errorf("form does not post to /wp-login.php?action=postpass")
	}
	if !strings.Contains(string(raw), "wp-login.php?action=postpass") {
		t.Errorf("capture does not post to wp-login.php?action=postpass")
	}
}
