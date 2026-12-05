package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
)

// M25 task 8.3: GET and DELETE /wp-json/wp/v2/posts/{id}/revisions through the
// real buildHandler on SQLite with an Application Password. They fail with 404
// until task 8.4 wires WithRESTRevisions in assembly.go.
func TestBuildHandlerRESTRevisions(t *testing.T) {
	env := newCustomWriteHandler(t, false)
	l := lifecycleHelper{t: t, env: env}
	secret := l.appPassword("admin")
	postID := createRESTRow(t, env, &env.Admin, "/wp-json/wp/v2/posts", "Revised")
	postPath := "/wp-json/wp/v2/posts/" + strconv.FormatInt(postID, 10)

	for _, title := range []string{"Second", "Third"} {
		rec := l.doAppPassword("admin", secret, http.MethodPut, postPath, `{"title":"`+title+`"}`)
		l.want(rec, http.StatusOK, "PUT post "+title)
	}

	rec := l.doAppPassword("admin", secret, http.MethodGet, postPath+"/revisions", "")
	l.want(rec, http.StatusOK, "GET revisions")
	var list []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode revisions: %v: %s", err, rec.Body.String())
	}
	if len(list) != 2 {
		t.Fatalf("revisions listed = %d, want 2: %s", len(list), rec.Body.String())
	}
	revID := int64(list[0]["id"].(float64))
	revPath := postPath + "/revisions/" + strconv.FormatInt(revID, 10)

	rec = l.doAppPassword("admin", secret, http.MethodDelete, revPath+"?force=true", "")
	l.want(rec, http.StatusOK, "DELETE revision force")
	if n := hardeningCount(t, env, "SELECT COUNT(*) FROM "+env.Prefix+"posts WHERE ID = ?", revID); n != 0 {
		t.Fatalf("revision row still present (%d)", n)
	}
	rec = l.doAppPassword("admin", secret, http.MethodGet, postPath+"/revisions", "")
	l.want(rec, http.StatusOK, "GET revisions after delete")
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list) != 1 {
		t.Fatalf("revisions after delete = %d (%v), want 1", len(list), err)
	}
}
