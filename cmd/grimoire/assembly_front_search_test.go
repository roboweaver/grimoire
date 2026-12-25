package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// M26 task 13.3: buildHandler wires content.SearchService into the front end.
// Removing WithFrontSearch from assembly.go makes ?s= render the home page and
// /search/term/ answer 404, failing this test.
func TestBuildHandlerFrontSearch(t *testing.T) {
	env := newCustomWriteHandler(t, false)
	insert := func(title, slug string) {
		t.Helper()
		if _, err := env.Repos.DB().ExecContext(context.Background(),
			"INSERT INTO "+env.Prefix+"posts (post_author, post_date, post_date_gmt, post_modified, post_modified_gmt, "+
				"post_content, post_title, post_excerpt, post_status, post_name, post_type, post_parent, guid) "+
				"VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
			1, hardeningRawDate, hardeningRawDate, hardeningRawDate, hardeningRawDate,
			"body", title, "", "publish", slug, "post", 0, ""); err != nil {
			t.Fatalf("seed %s: %v", slug, err)
		}
	}
	insert("Frontquokka alpha", "frontquokka-alpha")
	insert("Frontquokka beta", "frontquokka-beta")
	insert("Unrelated gamma", "unrelated-gamma")

	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		env.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}
	for _, path := range []string{"/?s=frontquokka", "/search/frontquokka/"} {
		rec := get(path)
		body := rec.Body.String()
		if rec.Code != http.StatusOK || !strings.Contains(body, "Frontquokka alpha") || !strings.Contains(body, "Frontquokka beta") {
			t.Errorf("GET %s = %d, want 200 listing both matches", path, rec.Code)
		}
		if strings.Contains(body, "Unrelated gamma") {
			t.Errorf("GET %s lists a non-matching post", path)
		}
	}
	home := get("/")
	if rec := get("/?s="); rec.Code != http.StatusOK || rec.Body.String() != home.Body.String() {
		t.Errorf("GET /?s= should render the home page")
	}
}
