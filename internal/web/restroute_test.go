package web_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/roboweaver/grimoire/internal/auth"
)

// M27 PR 2 (Requirement 5): GET /?rest_route=/... is served as the REST API and
// /index.php is a 301 to / (served as / when it carries a served key). Both are
// read on those two paths only.
//
// WordPress 7.2 honors rest_route on any path; the plan's defaults are implemented and the evidence
// is in docs/compatibility.md.

// rrSnapshot is everything a client can see of a response except Date.
func rrSnapshot(rec *httptest.ResponseRecorder) string {
	var b strings.Builder
	b.WriteString(http.StatusText(rec.Code))
	b.WriteString("\n")
	h := rec.Header().Clone()
	h.Del("Date")
	for _, k := range []string{"Content-Type", "Link", "X-Wp-Total", "X-Wp-Totalpages", "Location", "Allow"} {
		for _, v := range h.Values(k) {
			b.WriteString(k + ": " + v + "\n")
		}
	}
	b.WriteString(rec.Body.String())
	return b.String()
}

func rrDo(h http.Handler, method, target, body string, mod func(*http.Request)) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Host = "example.test"
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if mod != nil {
		mod(req)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestRestRouteEqualsPrettyRoute(t *testing.T) {
	h := newRESTRouter(t, &fakeSessions{})
	for _, c := range []struct{ rest, pretty string }{
		{"/?rest_route=/wp/v2/posts", "/wp-json/wp/v2/posts"},
		{"/?rest_route=%2Fwp%2Fv2%2Fposts", "/wp-json/wp/v2/posts"},
		{"/?rest_route=/wp/v2/posts/1", "/wp-json/wp/v2/posts/1"},
		{"/?rest_route=/wp/v2/types", "/wp-json/wp/v2/types"},
		{"/?rest_route=/", "/wp-json/"},
		{"/?rest_route=/wp/v2/nope", "/wp-json/wp/v2/nope"},
		{"/index.php?rest_route=/wp/v2/posts", "/wp-json/wp/v2/posts"},
	} {
		got, want := rrDo(h, http.MethodGet, c.rest, "", nil), rrDo(h, http.MethodGet, c.pretty, "", nil)
		if rrSnapshot(got) != rrSnapshot(want) {
			t.Errorf("GET %s differs from GET %s:\n--- rest_route\n%.300s\n--- pretty\n%.300s", c.rest, c.pretty, rrSnapshot(got), rrSnapshot(want))
		}
		if !strings.HasPrefix(c.pretty, "/wp-json/wp/v2/nope") && got.Code != http.StatusOK {
			t.Errorf("GET %s = %d, want 200", c.rest, got.Code)
		}
	}
}

func TestRestRouteKeepsOtherQuery(t *testing.T) {
	h := newRESTRouter(t, &fakeSessions{})
	got := rrDo(h, http.MethodGet, "/?rest_route=/wp/v2/posts&per_page=2&page=2", "", nil)
	want := rrDo(h, http.MethodGet, "/wp-json/wp/v2/posts?per_page=2&page=2", "", nil)
	if rrSnapshot(got) != rrSnapshot(want) {
		t.Errorf("paged rest_route differs:\n%.300s\n---\n%.300s", rrSnapshot(got), rrSnapshot(want))
	}
	// The key may follow the others, and an encoded value survives untouched.
	got = rrDo(h, http.MethodGet, "/?per_page=1&search=caf%C3%A9&rest_route=/wp/v2/posts", "", nil)
	want = rrDo(h, http.MethodGet, "/wp-json/wp/v2/posts?per_page=1&search=caf%C3%A9", "", nil)
	if rrSnapshot(got) != rrSnapshot(want) {
		t.Errorf("rest_route after other keys differs:\n%.300s\n---\n%.300s", rrSnapshot(got), rrSnapshot(want))
	}
}

func TestRestRouteAuth(t *testing.T) {
	// A session cookie authenticates as on the pretty route.
	fake := &fakeSessions{authPrincipal: auth.NewPrincipal(1, "admin", []string{"administrator"})}
	h := newRESTRouter(t, fake)
	for _, target := range []string{"/wp-json/wp/v2/users/me", "/?rest_route=/wp/v2/users/me"} {
		rec := rrDo(h, http.MethodGet, target, "", func(r *http.Request) { authed(r) })
		if rec.Code != http.StatusOK {
			t.Errorf("session GET %s = %d, want 200", target, rec.Code)
		}
	}
	// No credential gets the same answer as the pretty route.
	anon := newRESTRouter(t, &fakeSessions{})
	a, b := rrDo(anon, http.MethodGet, "/?rest_route=/wp/v2/users/me", "", nil), rrDo(anon, http.MethodGet, "/wp-json/wp/v2/users/me", "", nil)
	if a.Code != http.StatusUnauthorized && a.Code != http.StatusForbidden {
		t.Errorf("anonymous /users/me = %d, want 401 or 403", a.Code)
	}
	if rrSnapshot(a) != rrSnapshot(b) {
		t.Errorf("anonymous rest_route differs from the pretty route")
	}
	// An Application Password authenticates as on the pretty route.
	ah, _, ap := newAppPasswordWriteRESTRouter(t)
	secret := mintAppPassword(t, context.Background(), ap)
	for _, target := range []string{"/wp-json/wp/v2/users/me", "/?rest_route=/wp/v2/users/me"} {
		rec := rrDo(ah, http.MethodGet, target, "", func(r *http.Request) { r.SetBasicAuth("admin", secret) })
		if rec.Code != http.StatusOK {
			t.Errorf("app password GET %s = %d, want 200", target, rec.Code)
		}
	}
}

func TestRestRouteWrites(t *testing.T) {
	h, _, ap := newAppPasswordWriteRESTRouter(t)
	secret := mintAppPassword(t, context.Background(), ap)
	basic := func(r *http.Request) { r.SetBasicAuth("admin", secret) }
	rec := rrDo(h, http.MethodPost, "/?rest_route=/wp/v2/posts", `{"title":"Via rest_route","status":"draft"}`, basic)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /?rest_route=/wp/v2/posts = %d, body %s", rec.Code, rec.Body.String())
	}
	var id string
	body := rec.Body.String()
	if i := strings.Index(body, `"id":`); i >= 0 {
		for _, c := range body[i+5:] {
			if c < '0' || c > '9' {
				break
			}
			id += string(c)
		}
	}
	if id == "" {
		t.Fatalf("no id in %.200s", body)
	}
	rec = rrDo(h, http.MethodDelete, "/?rest_route=/wp/v2/posts/"+id+"&force=true", "", basic)
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE /?rest_route=/wp/v2/posts/%s = %d, body %s", id, rec.Code, rec.Body.String())
	}
	if rec := rrDo(h, http.MethodGet, "/wp-json/wp/v2/posts/"+id, "", basic); rec.Code != http.StatusNotFound {
		t.Errorf("deleted post still answers %d", rec.Code)
	}
}

func TestRestRouteTrailingSlash(t *testing.T) {
	h := newRESTRouter(t, &fakeSessions{})
	want := rrDo(h, http.MethodGet, "/wp-json/wp/v2/posts", "", nil)
	for _, target := range []string{"/?rest_route=/wp/v2/posts/", "/?rest_route=/wp/v2/posts//"} {
		if got := rrDo(h, http.MethodGet, target, "", nil); rrSnapshot(got) != rrSnapshot(want) {
			t.Errorf("GET %s differs from the pretty route (%d)", target, got.Code)
		}
	}
}

func TestRestRouteBadRoutes(t *testing.T) {
	h := newRESTRouter(t, &fakeSessions{})
	for _, target := range []string{
		"/?rest_route=wp/v2/posts",
		"/?rest_route=/a/../admin/api/posts",
		"/?rest_route=/..",
		"/?rest_route=/../admin/api/posts",
		"/?rest_route=/wp/v2/posts/..",
		"/?rest_route=%2F..%2Fadmin",
		"/?rest_route=posts",
	} {
		rec := rrDo(h, http.MethodGet, target, "", nil)
		if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"rest_no_route"`) {
			t.Errorf("GET %s = %d %.120s, want 404 rest_no_route", target, rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Header().Get("Content-Type"), "html") {
			t.Errorf("GET %s answered HTML", target)
		}
	}
}

func TestRestRouteArrayIs400(t *testing.T) {
	h := newRESTRouter(t, &fakeSessions{})
	for _, target := range []string{"/?rest_route[]=x", "/?rest_route[k]=x", "/?rest_route=/wp/v2/posts&rest_route[]=x"} {
		rec := rrDo(h, http.MethodGet, target, "", nil)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"rest_path_invalid_type"`) {
			t.Errorf("GET %s = %d %.120s, want 400 rest_path_invalid_type", target, rec.Code, rec.Body.String())
		}
	}
}

func TestRestRouteRepeatedFirstWins(t *testing.T) {
	h := newRESTRouter(t, &fakeSessions{})
	want := rrDo(h, http.MethodGet, "/wp-json/wp/v2/posts", "", nil)
	if got := rrDo(h, http.MethodGet, "/?rest_route=/wp/v2/posts&rest_route=/wp/v2/types", "", nil); rrSnapshot(got) != rrSnapshot(want) {
		t.Errorf("repeated rest_route did not use the first value")
	}
}

func TestRestRouteEmptyIgnored(t *testing.T) {
	h := newRESTRouter(t, &fakeSessions{})
	home := rrDo(h, http.MethodGet, "/", "", nil)
	got := rrDo(h, http.MethodGet, "/?rest_route=", "", nil)
	if got.Code != http.StatusOK || got.Body.String() != home.Body.String() {
		t.Errorf("GET /?rest_route= = %d, want the home page", got.Code)
	}
}

func TestRestRouteNoRESTServer(t *testing.T) {
	h := newTestServerSeeded(t, "", nil)
	home := rrDo(h, http.MethodGet, "/", "", nil)
	got := rrDo(h, http.MethodGet, "/?rest_route=/wp/v2/posts", "", nil)
	if got.Code != http.StatusOK || got.Body.String() != home.Body.String() {
		t.Errorf("without a REST server GET /?rest_route=/wp/v2/posts = %d, want the home page", got.Code)
	}
}

func TestIndexPHPRedirectsHome(t *testing.T) {
	h := newQueryServer(t, structPostName, nil)
	// Keys the query routes serve: /index.php behaves as /.
	same := func(a, b string) {
		t.Helper()
		ra, rb := rrDo(h, http.MethodGet, a, "", nil), rrDo(h, http.MethodGet, b, "", nil)
		if rrSnapshot(ra) != rrSnapshot(rb) {
			t.Errorf("GET %s differs from GET %s: %d vs %d", a, b, ra.Code, rb.Code)
		}
	}
	same("/index.php?p=1", "/?p=1")
	same("/index.php?m=2024", "/?m=2024")
	same("/index.php?m=2024051712", "/?m=2024051712")
	same("/index.php?page_id=601", "/?page_id=601")
	same("/index.php?foo=bar&p=1", "/?foo=bar&p=1")
	// A bare /index.php, or one with other keys only, is a 301 to / that keeps
	// the query byte for byte (WordPress 7.2, measured).
	for _, c := range []struct{ method, from, to string }{
		{http.MethodGet, "/index.php", "/"},
		{http.MethodHead, "/index.php", "/"},
		{http.MethodGet, "/index.php?foo=bar", "/?foo=bar"},
		{http.MethodGet, "/index.php?b=2&a=%20x", "/?b=2&a=%20x"},
	} {
		rec := rrDo(h, c.method, c.from, "", nil)
		if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != c.to {
			t.Errorf("%s %s = %d %q, want 301 %s", c.method, c.from, rec.Code, rec.Header().Get("Location"), c.to)
		}
	}
	// WordPress serves a POST to /index.php (200); so does grimoire, as /.
	if rec := rrDo(h, http.MethodPost, "/index.php", "", nil); rec.Header().Get("Location") != "" {
		t.Errorf("POST /index.php redirected to %q, want it served", rec.Header().Get("Location"))
	}
	// Other index.php paths are not special.
	for _, p := range []string{"/index.php/", "/index.php/hello-1/", "/index.php/wp-json/"} {
		if rec := rrDo(h, http.MethodGet, p, "", nil); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404 (unchanged)", p, rec.Code)
		}
	}
}
func TestRestRouteOnlyOnHome(t *testing.T) {
	h := newQueryServer(t, structPostName, nil)
	plain := rrDo(h, http.MethodGet, "/hello-1/", "", nil)
	got := rrDo(h, http.MethodGet, "/hello-1/?rest_route=/wp/v2/posts", "", nil)
	if got.Code != http.StatusOK || got.Body.String() != plain.Body.String() {
		t.Errorf("GET /hello-1/?rest_route=... = %d, want the post", got.Code)
	}
	if strings.Contains(got.Header().Get("Content-Type"), "json") {
		t.Errorf("rest_route was honored off the home route")
	}
}
