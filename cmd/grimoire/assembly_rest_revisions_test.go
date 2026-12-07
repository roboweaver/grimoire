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

// M25 task 12.3: POST /wp-json/wp/v2/posts/{id}/autosaves through the real
// buildHandler. It fails with 404 until task 12.4 wires the autosave service.
func TestBuildHandlerRESTAutosaves(t *testing.T) {
	env := newCustomWriteHandler(t, false)
	l := lifecycleHelper{t: t, env: env}
	secret := l.appPassword("author")
	postID := createRESTRow(t, env, &env.Author, "/wp-json/wp/v2/posts", "Autosaved")
	postPath := "/wp-json/wp/v2/posts/" + strconv.FormatInt(postID, 10)
	parentContent := func() string {
		var c string
		if err := env.Repos.DB().QueryRow("SELECT post_content FROM "+env.Prefix+"posts WHERE ID = ?", postID).Scan(&c); err != nil {
			t.Fatalf("read parent: %v", err)
		}
		return c
	}
	before := parentContent()

	rec := l.doAppPassword("author", secret, http.MethodPost, postPath+"/autosaves", `{"title":"A","content":"<script>alert(1)</script><em>kept</em>"}`)
	l.want(rec, http.StatusOK, "POST autosave")
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v: %s", err, rec.Body.String())
	}
	if got["parent"].(float64) != float64(postID) {
		t.Fatalf("parent = %v, want %d", got["parent"], postID)
	}
	if raw := got["content"].(map[string]any)["raw"]; raw != "<em>kept</em>" {
		t.Fatalf("autosave content.raw = %v, want the sanitized content", raw)
	}
	var stored string
	if err := env.Repos.DB().QueryRow("SELECT post_content FROM "+env.Prefix+"posts WHERE post_type = 'revision' AND post_parent = ?", postID).Scan(&stored); err != nil || stored != "<em>kept</em>" {
		t.Fatalf("stored autosave content = %q (%v), want <em>kept</em>", stored, err)
	}
	if after := parentContent(); after != before {
		t.Fatalf("parent post_content changed: %q -> %q", before, after)
	}
	rec = l.doAppPassword("author", secret, http.MethodGet, postPath+"/autosaves", "")
	l.want(rec, http.StatusOK, "GET autosaves")
	var list []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list) != 1 {
		t.Fatalf("autosaves = %d (%v), want 1: %s", len(list), err, rec.Body.String())
	}
}
