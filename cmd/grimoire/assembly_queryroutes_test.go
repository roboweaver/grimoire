package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// M27 PR 2: the query-string routes through buildHandler, the one place the
// whole stack is wired together. Fixture: seedPagination (post-01..post-25 by
// admin in category x, post 1001 dated 2024-04-01 10:00:00; books 2001..).
func TestBuildHandlerQueryRoutes(t *testing.T) {
	cases := []struct {
		name, structure, post, book string
	}{
		{"postname", "/%postname%/", "/post-01/", "/book/book-01/"},
		{"category", "/%category%/%postname%/", "/x/post-01/", "/book/book-01/"},
		{"flat", "", "/post-01", "/book/book-01"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := paginationHandler(t, tc.structure, true)
			get := func(path string) *httptest.ResponseRecorder {
				req := httptest.NewRequest(http.MethodGet, path, nil)
				req.Host = "example.test"
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				return rec
			}
			for _, q := range []string{"/?p=1001", "/?page_id=1001", "/index.php?p=1001"} {
				rec := get(q)
				if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != tc.post {
					t.Errorf("GET %s = %d %q, want 301 %s", q, rec.Code, rec.Header().Get("Location"), tc.post)
				}
			}
			if rec := get("/index.php?a=%20b"); rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != "/?a=%20b" {
				t.Errorf("GET /index.php?a=%%20b = %d %q, want 301 /?a=%%20b", rec.Code, rec.Header().Get("Location"))
			}
			if rec := get("/index.php"); rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != "/" {
				t.Errorf("GET /index.php = %d %q, want 301 /", rec.Code, rec.Header().Get("Location"))
			}
			if rec := get("/?p=1001&a=%20b"); rec.Header().Get("Location") != tc.post+"?a=%20b" {
				t.Errorf("redirect lost the other query: %q", rec.Header().Get("Location"))
			}
			if rec := get("/?p=2001"); rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != tc.book {
				t.Errorf("GET /?p=2001 = %d %q, want 301 %s", rec.Code, rec.Header().Get("Location"), tc.book)
			}
			if rec := get(tc.post); rec.Code != http.StatusOK {
				t.Errorf("GET %s = %d, want 200 (the redirect target must not loop)", tc.post, rec.Code)
			}
			if rec := get("/?p=99999"); rec.Code != http.StatusNotFound {
				t.Errorf("GET /?p=99999 = %d, want 404", rec.Code)
			}
			rest := get("/?rest_route=/wp/v2/posts/1001")
			want := get("/wp-json/wp/v2/posts/1001")
			if rest.Code != http.StatusOK || rest.Body.String() != want.Body.String() {
				t.Errorf("GET /?rest_route=/wp/v2/posts/1001 = %d, want the pretty route's response", rest.Code)
			}
			if !strings.Contains(rest.Header().Get("Content-Type"), "json") {
				t.Errorf("rest_route Content-Type = %q", rest.Header().Get("Content-Type"))
			}
			for _, m := range []struct{ q, heading string }{
				{"2024040110", "1 April 2024, 10:00"},
				{"202404011000", "1 April 2024, 10:00"},
				{"20240401100000", "1 April 2024, 10:00:00"},
			} {
				rec := get("/?m=" + m.q)
				body := rec.Body.String()
				if rec.Code != http.StatusOK || !strings.Contains(body, m.heading) || !strings.Contains(body, "Post 01") {
					t.Errorf("GET /?m=%s = %d, want the time archive %q listing Post 01", m.q, rec.Code, m.heading)
				}
			}
		})
	}
}
