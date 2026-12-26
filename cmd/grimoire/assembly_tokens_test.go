package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// M27 PR 1: a %category% or %author% structure through buildHandler, the one
// place the enricher is wired into both the web Server and the REST mapper. A
// handler test that builds its own Server cannot catch a missing wiring call
// here: the Server would panic at Routes (requirePathDeps), and a mapper
// without the enricher would advertise a link the Server redirects.
//
// Fixture: seedPagination -- posts post-01..post-25 by author admin, all in
// category x.
func TestBuildHandlerCategoryStructure(t *testing.T) {
	cases := []struct {
		name, structure, canonical, wrong string
	}{
		{"category", "/%category%/%postname%/", "/x/post-01/", "/nope/post-01/"},
		// The author nicename is "admin", which is also the admin SPA's prefix,
		// so %author% is exercised behind %category% here.
		{"category and author", "/%category%/%author%/%postname%/", "/x/admin/post-01/", "/x/nope/post-01/"},
		{"category and time", "/%category%/%hour%/%postname%/", "/x/10/post-01/", "/post-01"},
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
			if rec := get(tc.canonical); rec.Code != http.StatusOK {
				t.Fatalf("GET %s = %d, want 200", tc.canonical, rec.Code)
			}
			rec := get(tc.wrong + "?a=%20b")
			if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != tc.canonical+"?a=%20b" {
				t.Fatalf("GET %s = %d %q, want 301 %s?a=%%20b", tc.wrong, rec.Code, rec.Header().Get("Location"), tc.canonical)
			}
			rest := get("/wp-json/wp/v2/posts/1001")
			if rest.Code != http.StatusOK {
				t.Fatalf("REST post = %d", rest.Code)
			}
			var obj map[string]any
			if err := json.Unmarshal(rest.Body.Bytes(), &obj); err != nil {
				t.Fatal(err)
			}
			link, _ := obj["link"].(string)
			if !strings.HasSuffix(link, tc.canonical) {
				t.Errorf("REST link = %q, want it to end with %q (the URL the site serves at 200)", link, tc.canonical)
			}
			// Archives keep working beside the wide post shape.
			for _, path := range []string{"/category/x/", "/author/admin/", "/library/"} {
				if rec := get(path); rec.Code != http.StatusOK {
					t.Errorf("GET %s = %d, want 200", path, rec.Code)
				}
			}
		})
	}
}
