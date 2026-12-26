package web_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/roboweaver/grimoire/internal/admin"
)

// adminReq issues method path against h, optionally carrying the session cookie
// newFullRouterAdmin's fake authenticates as an administrator.
func adminReq(h http.Handler, method, path string, session bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	req.Host = "example.test"
	if session {
		req.AddCookie(&http.Cookie{Name: "grimoire_session", Value: "raw-token"})
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestAdminDefaultPathServesSPAAndAPI(t *testing.T) {
	h, _ := newFullRouterAdmin(t, "/%postname%/", "editor", admin.DefaultPath, true)

	rec := adminReq(h, http.MethodGet, admin.DefaultPath+"/", true)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s/ = %d, want 200", admin.DefaultPath, rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `window.__GRIMOIRE_ADMIN_BASE__="`+admin.DefaultPath+`"`) {
		t.Errorf("index.html lacks the injected base path %q: %.300s", admin.DefaultPath, body)
	}
	if !strings.Contains(body, `"`+admin.DefaultPath+`/assets/`) || strings.Contains(body, `"/admin/assets/`) {
		t.Errorf("index.html asset URLs not rewritten to %s/assets/: %.400s", admin.DefaultPath, body)
	}
	if rec := adminReq(h, http.MethodGet, admin.DefaultPath+"/api/session", true); rec.Code != http.StatusOK {
		t.Errorf("GET %s/api/session = %d, want 200", admin.DefaultPath, rec.Code)
	}
}

func TestAdminCustomPath(t *testing.T) {
	h, _ := newFullRouterAdmin(t, "/%postname%/", "editor", "/ops/console", false)
	if rec := adminReq(h, http.MethodGet, "/ops/console/", true); rec.Code != http.StatusOK ||
		!strings.Contains(rec.Body.String(), `window.__GRIMOIRE_ADMIN_BASE__="/ops/console"`) {
		t.Fatalf("GET /ops/console/ = %d body %.200s", rec.Code, rec.Body.String())
	}
	if rec := adminReq(h, http.MethodGet, "/ops/console/api/session", true); rec.Code != http.StatusOK {
		t.Errorf("GET /ops/console/api/session = %d, want 200", rec.Code)
	}
	if rec := adminReq(h, http.MethodGet, "/ops/console/posts/42", true); rec.Code != http.StatusOK {
		t.Errorf("SPA client route = %d, want 200 index fallback", rec.Code)
	}
	// Legacy alias off: /admin is not an admin surface and not a redirect.
	for _, p := range []string{"/admin/", "/admin/api/session"} {
		if rec := adminReq(h, http.MethodGet, p, true); rec.Code == http.StatusOK || rec.Code == http.StatusTemporaryRedirect {
			t.Errorf("GET %s = %d with the legacy alias off, want it unserved", p, rec.Code)
		}
	}
}

func TestAdminLegacyAliasRedirectsSPAEntryPoints(t *testing.T) {
	h, _ := newFullRouterAdmin(t, "/%postname%/", "editor", admin.DefaultPath, true)
	cases := []struct{ method, path, want string }{
		{http.MethodGet, "/admin", admin.DefaultPath + "/"},
		{http.MethodGet, "/admin/", admin.DefaultPath + "/"},
		{http.MethodGet, "/admin/assets/index-abc.js", admin.DefaultPath + "/assets/index-abc.js"},
		{http.MethodGet, "/admin/api/session", admin.DefaultPath + "/api/session"},
		{http.MethodGet, "/admin/api/posts?status=draft&page=2", admin.DefaultPath + "/api/posts?status=draft&page=2"},
		// Method-preserving so a write by an old client survives the hop.
		{http.MethodPost, "/admin/api/posts", admin.DefaultPath + "/api/posts"},
	}
	for _, c := range cases {
		rec := adminReq(h, c.method, c.path, true)
		if rec.Code != http.StatusTemporaryRedirect {
			t.Errorf("%s %s = %d, want 307", c.method, c.path, rec.Code)
			continue
		}
		if got := rec.Header().Get("Location"); got != c.want {
			t.Errorf("%s %s Location = %q, want %q", c.method, c.path, got, c.want)
		}
	}
}

func TestAdminLegacyAliasDoesNotShadowAdminAuthor(t *testing.T) {
	for _, structure := range []string{structAuthorNameT, "/%author%/%category%/%postname%/"} {
		h, _ := newFullRouterAdmin(t, structure, "admin", admin.DefaultPath, true)
		path := "/admin/hello-1/"
		if structure != structAuthorNameT {
			path = "/admin/zeta/hello-1/"
		}
		rec := adminReq(h, http.MethodGet, path, false)
		if rec.Code != http.StatusOK {
			t.Errorf("%s: GET %s = %d (Location %q), want 200", structure, path, rec.Code, rec.Header().Get("Location"))
		}
	}
	h, _ := newFullRouterAdmin(t, structAuthorNameT, "admin", admin.DefaultPath, true)
	rec := adminReq(h, http.MethodGet, "/admin/hello-1", false)
	if rec.Code != http.StatusMovedPermanently || !strings.HasSuffix(rec.Header().Get("Location"), "/admin/hello-1/") {
		t.Errorf("GET /admin/hello-1 = %d Location %q, want 301 to /admin/hello-1/", rec.Code, rec.Header().Get("Location"))
	}
	// An unknown path under /admin/ is the content router's 404, not the admin's.
	if rec := adminReq(h, http.MethodGet, "/admin/no-such-post/", false); rec.Code != http.StatusNotFound {
		t.Errorf("GET /admin/no-such-post/ = %d, want 404", rec.Code)
	}
}

func TestAdminLoginRedirectHonorsConfiguredPath(t *testing.T) {
	h, _ := newFullRouterAdmin(t, "/%postname%/", "editor", admin.DefaultPath, true)
	rec := adminReq(h, http.MethodGet, admin.DefaultPath+"/", false)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("signed-out GET %s/ = %d, want 303", admin.DefaultPath, rec.Code)
	}
	want := "/login?redirect=%2F" + strings.TrimPrefix(admin.DefaultPath, "/") + "%2F"
	if got := rec.Header().Get("Location"); got != want {
		t.Errorf("Location = %q, want %q", got, want)
	}
	// The unauthenticated API answers 401 JSON at the configured path.
	if rec := adminReq(h, http.MethodGet, admin.DefaultPath+"/api/session", false); rec.Code != http.StatusUnauthorized {
		t.Errorf("signed-out API = %d, want 401", rec.Code)
	}
}

// The session cookie is site-wide (Path=/): the REST API, the front end and the
// admin all authenticate with it, so it must not be scoped to the admin mount.
func TestSessionCookiePathIsSiteWide(t *testing.T) {
	// authhandlers sets Path "/" literally; this pins that it is independent of
	// the admin mount by reading the login form flow's cookie on a moved admin.
	h, _ := newFullRouterAdmin(t, "/%postname%/", "editor", admin.DefaultPath, true)
	rec := adminReq(h, http.MethodGet, "/login", false)
	for _, c := range rec.Result().Cookies() {
		if c.Path != "/" {
			t.Errorf("cookie %s Path = %q, want /", c.Name, c.Path)
		}
	}
}
