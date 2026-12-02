package main

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

// M24 task 13.5: buildHandler wires content.SearchService into the REST
// router. Removing WithRESTSearch from assembly.go makes the route answer
// 404 rest_no_route and this test fail.
func TestBuildHandlerSearch(t *testing.T) {
	env := newCustomWriteHandler(t, false)
	insert := func(title, status string) int64 {
		t.Helper()
		res, err := env.Repos.DB().ExecContext(context.Background(),
			"INSERT INTO "+env.Prefix+"posts (post_author, post_date, post_date_gmt, post_modified, post_modified_gmt, "+
				"post_content, post_title, post_excerpt, post_status, post_name, post_type, post_parent, guid) "+
				"VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
			1, hardeningRawDate, hardeningRawDate, hardeningRawDate, hardeningRawDate,
			"body", title, "", status, "search-"+status, "post", 0, "")
		if err != nil {
			t.Fatalf("seed %s: %v", status, err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			t.Fatalf("seed %s id: %v", status, err)
		}
		return id
	}
	published := insert("Quokkaword published", "publish")
	draft := insert("Quokkaword draft", "draft")

	rec := doJSON(t, env.Handler, nil, http.MethodGet, "/wp-json/wp/v2/search?search=quokkaword", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET search status = %d, want 200; body %s", rec.Code, rec.Body.String())
	}
	var hits []struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &hits); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	if len(hits) != 1 || hits[0].ID != published {
		t.Fatalf("hits = %+v, want only post %d (draft %d must be absent)", hits, published, draft)
	}
}
