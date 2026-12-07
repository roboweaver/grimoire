package web_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// M25 PR 3 (Req 10-12): GET and POST /{posts,pages,handbook}/{id}/autosaves and
// GET .../autosaves/{aid}. Same harness as the revision tests.

var rrEditor2 = rrPrincipal(6, "editor", "edit_handbooks", "edit_others_handbooks", "edit_published_handbooks", "delete_handbooks", "delete_others_handbooks", "delete_published_handbooks")

func raPath(base string, parent int64, tail string) string {
	return "/wp-json/wp/v2/" + base + "/" + strconv.FormatInt(parent, 10) + "/autosaves" + tail
}

func (e *rrEnv) postRow(t *testing.T, id int64) (title, body, status, modified string) {
	t.Helper()
	err := e.repos.DB().QueryRow("SELECT post_title, post_content, post_status, post_modified FROM wp_posts WHERE ID = ?", id).Scan(&title, &body, &status, &modified)
	if err != nil {
		t.Fatalf("read post %d: %v", id, err)
	}
	return
}

func TestRESTAutosavesCreateListAndOverwrite(t *testing.T) {
	e := newRREnv(t)
	for _, base := range []string{"posts", "pages", "handbook"} {
		t.Run(base, func(t *testing.T) {
			parent := e.parentOf(base)
			h1 := e.server(t, rrEditor, true, 0)
			rrEmpty := e.do(h1, rrEditor, http.MethodGet, raPath(base, parent, ""), "", true)
			if got := rrList(t, rrEmpty); len(got) != 0 {
				t.Fatalf("list = %v, want empty", got)
			}
			if strings.TrimSpace(rrEmpty.Body.String()) != "[]" {
				t.Fatalf("empty list body = %q, want []", rrEmpty.Body.String())
			}
			title0, body0, status0, mod0 := e.postRow(t, parent)

			rec := e.do(h1, rrEditor, http.MethodPost, raPath(base, parent, ""), `{"title":"Auto T","content":"<p>auto body</p>","excerpt":"auto ex","status":"trash","slug":"zzz"}`, true)
			first := rrObj(t, rec) // 200, not 201
			if int64(first["parent"].(float64)) != parent {
				t.Fatalf("parent = %v, want %d", first["parent"], parent)
			}
			content := first["content"].(map[string]any)
			if content["raw"] != "<p>auto body</p>" {
				t.Fatalf("content.raw = %v, want edit context", content["raw"])
			}
			if first["title"].(map[string]any)["raw"] != "Auto T" || first["excerpt"].(map[string]any)["raw"] != "auto ex" {
				t.Fatalf("title/excerpt = %v / %v", first["title"], first["excerpt"])
			}
			if !strings.Contains(first["slug"].(string), "autosave") {
				t.Fatalf("slug = %v, want an autosave slug", first["slug"])
			}
			if _, has := first["preview_link"]; has {
				t.Fatal("preview_link present, want it omitted")
			}
			aid := int64(first["id"].(float64))

			// The parent is never written.
			title1, body1, status1, mod1 := e.postRow(t, parent)
			if title0 != title1 || body0 != body1 || status0 != status1 || mod0 != mod1 {
				t.Fatalf("parent changed: (%q,%q,%q,%q) -> (%q,%q,%q,%q)", title0, body0, status0, mod0, title1, body1, status1, mod1)
			}

			// Same caller again: same row.
			second := rrObj(t, e.do(h1, rrEditor, http.MethodPost, raPath(base, parent, ""), `{"content":{"raw":"<p>second</p>"},"title":{"raw":"T2"}}`, true))
			if int64(second["id"].(float64)) != aid {
				t.Fatalf("second POST id = %v, want %d (overwrite in place)", second["id"], aid)
			}
			if second["content"].(map[string]any)["raw"] != "<p>second</p>" || second["title"].(map[string]any)["raw"] != "T2" {
				t.Fatalf("second = %v", second)
			}
			if second["excerpt"].(map[string]any)["raw"] != "auto ex" {
				t.Fatalf("omitted excerpt = %v, want the earlier autosave's value", second["excerpt"])
			}
			if n := e.count(t, "SELECT COUNT(*) FROM wp_posts WHERE post_type = 'revision' AND post_parent = ? AND post_name LIKE '%-autosave%' AND post_author = 5", parent); n != 1 {
				t.Fatalf("autosave rows of caller = %d, want 1", n)
			}

			// Another editor adds a second row.
			h2 := e.server(t, rrEditor2, true, 0)
			other := rrObj(t, e.do(h2, rrEditor2, http.MethodPost, raPath(base, parent, ""), `{"title":"Other","content":"c"}`, true))
			if int64(other["id"].(float64)) == aid {
				t.Fatal("other editor overwrote the first editor's autosave")
			}
			list := rrList(t, e.do(h2, rrEditor2, http.MethodGet, raPath(base, parent, ""), "", true))
			if len(list) != 2 {
				t.Fatalf("list has %d autosaves, want 2 (all authors)", len(list))
			}
			// Autosaves never appear in the revision list.
			if got := rrList(t, e.do(h2, rrEditor2, http.MethodGet, rrPath(base, parent, ""), "", true)); len(got) != 0 {
				t.Fatalf("revision list = %v, want no autosave rows", got)
			}
			// And POST never makes a regular revision.
			if n := e.count(t, "SELECT COUNT(*) FROM wp_posts WHERE post_type = 'revision' AND post_parent = ? AND post_name NOT LIKE '%-autosave%'", parent); n != 0 {
				t.Fatalf("regular revisions = %d, want 0", n)
			}
		})
	}
}

func TestRESTAutosavesOwnDraftParentUntouched(t *testing.T) {
	e := newRREnv(t)
	title0, body0, status0, mod0 := e.postRow(t, e.draft)
	h := e.server(t, rrAuthor1, true, 0)
	rrObj(t, e.do(h, rrAuthor1, http.MethodPost, raPath("posts", e.draft, ""), `{"title":"mine","content":"<p>mine</p>"}`, true))
	title1, body1, status1, mod1 := e.postRow(t, e.draft)
	if title0 != title1 || body0 != body1 || status0 != status1 || mod0 != mod1 {
		t.Fatalf("own draft parent changed: (%q,%q,%q,%q) -> (%q,%q,%q,%q)", title0, body0, status0, mod0, title1, body1, status1, mod1)
	}
}

func TestRESTAutosavesFirstSaveStartsFromParent(t *testing.T) {
	e := newRREnv(t)
	h := e.server(t, rrEditor, true, 0)
	got := rrObj(t, e.do(h, rrEditor, http.MethodPost, raPath("posts", e.post, ""), `{"title":"Only title"}`, true))
	if got["content"].(map[string]any)["raw"] != "<p>body rr-post</p>" {
		t.Fatalf("content = %v, want the parent's content for an omitted field", got["content"])
	}
}

func TestRESTAutosavesBodyValidation(t *testing.T) {
	e := newRREnv(t)
	h := e.server(t, rrEditor, true, 0)
	for _, body := range []string{`{"content":5}`, `{"title":["x"]}`, `{"excerpt":{"raw":3}}`, `{"content":{"rendered":"x"}}`} {
		rrWant(t, e.do(h, rrEditor, http.MethodPost, raPath("posts", e.post, ""), body, true), http.StatusBadRequest, "rest_invalid_param")
	}
	rrWant(t, e.do(h, rrEditor, http.MethodPost, raPath("posts", e.post, ""), `{not json`, true), http.StatusBadRequest, "rest_invalid_param")
	if n := e.count(t, "SELECT COUNT(*) FROM wp_posts WHERE post_type = 'revision'"); n != 0 {
		t.Fatalf("revision rows = %d after invalid bodies, want 0", n)
	}
	// An empty body is {} and saves the parent's own fields.
	rrObj(t, e.do(h, rrEditor, http.MethodPost, raPath("posts", e.post, ""), ``, true))
}

func TestRESTAutosavesSanitized(t *testing.T) {
	e := newRREnv(t)
	dirty := `{"title":"<b>t</b>","content":"<script>alert(1)</script><em>x</em>"}`
	got := rrObj(t, e.do(e.server(t, rrAuthor1, true, 0), rrAuthor1, http.MethodPost, raPath("posts", e.draft, ""), dirty, true))
	if got["content"].(map[string]any)["raw"] != "<em>x</em>" || got["title"].(map[string]any)["raw"] != "t" {
		t.Fatalf("author autosave = %v, want sanitized", got)
	}
	raw := rrObj(t, e.do(e.server(t, rrEditor, true, 0), rrEditor, http.MethodPost, raPath("posts", e.post, ""), dirty, true))
	if raw["content"].(map[string]any)["raw"] != `<script>alert(1)</script><em>x</em>` {
		t.Fatalf("editor (unfiltered_html) content = %v, want it kept", raw["content"])
	}
}

func TestRESTAutosavesAdminAPISanitized(t *testing.T) {
	e := newRREnv(t)
	h := e.server(t, rrAuthor1, true, 0)
	rec := e.do(h, rrAuthor1, http.MethodPost, "/admin/api/posts/"+strconv.FormatInt(e.draft, 10)+"/autosave", `{"title":"t","content":"<script>x</script><em>y</em>"}`, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin autosave = %d: %s", rec.Code, rec.Body.String())
	}
	var content string
	if err := e.repos.DB().QueryRow("SELECT post_content FROM wp_posts WHERE post_type = 'revision' AND post_parent = ?", e.draft).Scan(&content); err != nil {
		t.Fatal(err)
	}
	if content != "<em>y</em>" {
		t.Fatalf("admin autosave stored %q, want sanitized", content)
	}
}

func TestRESTAutosavesAccess(t *testing.T) {
	e := newRREnv(t)
	cases := []struct {
		name   string
		actor  rrActor
		method string
		path   string
		body   string
		status int
		code   string
	}{
		{"list anon", rrAnon, http.MethodGet, raPath("posts", e.post, ""), "", http.StatusUnauthorized, "rest_cannot_read"},
		{"list subscriber", rrSubscriber, http.MethodGet, raPath("posts", e.post, ""), "", http.StatusForbidden, "rest_cannot_read"},
		{"list author on another's draft", rrAuthor1, http.MethodGet, raPath("posts", e.other, ""), "", http.StatusForbidden, "rest_cannot_read"},
		{"create anon", rrAnon, http.MethodPost, raPath("posts", e.post, ""), `{}`, http.StatusUnauthorized, "rest_cannot_edit"},
		{"create subscriber", rrSubscriber, http.MethodPost, raPath("posts", e.post, ""), `{}`, http.StatusForbidden, "rest_cannot_edit"},
		{"create author on another's post", rrAuthor1, http.MethodPost, raPath("posts", e.other, ""), `{}`, http.StatusForbidden, "rest_cannot_edit"},
		{"create id 0", rrEditor, http.MethodPost, raPath("posts", 0, ""), `{}`, http.StatusNotFound, "rest_post_invalid_id"},
		{"create absent parent", rrEditor, http.MethodPost, raPath("posts", 987654, ""), `{}`, http.StatusNotFound, "rest_post_invalid_parent"},
		{"create page id on /posts", rrEditor, http.MethodPost, raPath("posts", e.page, ""), `{}`, http.StatusNotFound, "rest_post_invalid_parent"},
		{"list page id on /posts", rrEditor, http.MethodGet, raPath("posts", e.page, ""), "", http.StatusNotFound, "rest_post_invalid_parent"},
		{"item anon", rrAnon, http.MethodGet, raPath("posts", e.post, "/1"), "", http.StatusUnauthorized, "rest_cannot_read"},
		{"item id 0 parent", rrEditor, http.MethodGet, raPath("posts", 0, "/1"), "", http.StatusNotFound, "rest_post_invalid_id"},
		{"item missing", rrEditor, http.MethodGet, raPath("posts", e.post, "/987654"), "", http.StatusNotFound, "rest_post_no_autosave"},
		{"list bad context", rrEditor, http.MethodGet, raPath("posts", e.post, "?context=bogus"), "", http.StatusBadRequest, "rest_invalid_param"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rrWant(t, e.do(e.server(t, c.actor, true, 0), c.actor, c.method, c.path, c.body, true), c.status, c.code)
		})
	}
	if n := e.count(t, "SELECT COUNT(*) FROM wp_posts WHERE post_type = 'revision'"); n != 0 {
		t.Fatalf("denied requests wrote %d rows", n)
	}
}

func TestRESTAutosavesItem(t *testing.T) {
	e := newRREnv(t)
	h := e.server(t, rrEditor, true, 0)
	aid := int64(rrObj(t, e.do(h, rrEditor, http.MethodPost, raPath("posts", e.post, ""), `{"title":"A","content":"<p>a</p>"}`, true))["id"].(float64))
	other := int64(rrObj(t, e.do(h, rrEditor, http.MethodPost, raPath("pages", e.page, ""), `{"title":"P"}`, true))["id"].(float64))
	rid := e.rev(t, e.post, "Normal", "<p>n</p>", "", "2024-05-01 10:00:00", false)

	got := rrObj(t, e.do(h, rrEditor, http.MethodGet, raPath("posts", e.post, "/"+strconv.FormatInt(aid, 10)+"?context=edit"), "", true))
	if int64(got["id"].(float64)) != aid || got["content"].(map[string]any)["raw"] != "<p>a</p>" {
		t.Fatalf("item = %v", got)
	}
	view := rrObj(t, e.do(h, rrEditor, http.MethodGet, raPath("posts", e.post, "/"+strconv.FormatInt(aid, 10)), "", true))
	if _, has := view["content"].(map[string]any)["raw"]; has {
		t.Fatalf("view context carries raw: %v", view["content"])
	}
	for name, id := range map[string]int64{"revision id": rid, "another parent's autosave": other} {
		rrWant(t, e.do(h, rrEditor, http.MethodGet, raPath("posts", e.post, "/"+strconv.FormatInt(id, 10)), "", true), http.StatusNotFound, "rest_post_no_autosave")
		_ = name
	}
}

func TestRESTAutosavesUnsupportedMethods(t *testing.T) {
	e := newRREnv(t)
	h := e.server(t, rrEditor, true, 0)
	for _, m := range []string{http.MethodPut, http.MethodPatch, http.MethodDelete} {
		for _, tail := range []string{"", "/5"} {
			rrWant(t, e.do(h, rrEditor, m, raPath("posts", e.post, tail), `{}`, true), http.StatusNotImplemented, "rest_cannot_edit")
		}
	}
}

func TestRESTAutosavesCSRF(t *testing.T) {
	e := newRREnv(t)
	h := e.server(t, rrEditor, true, 0)
	rrWant(t, e.do(h, rrEditor, http.MethodPost, raPath("posts", e.post, ""), `{"title":"x"}`, false), http.StatusForbidden, "rest_forbidden")
	if n := e.count(t, "SELECT COUNT(*) FROM wp_posts WHERE post_type = 'revision'"); n != 0 {
		t.Fatalf("CSRF-less POST wrote %d rows", n)
	}
}

func TestRESTAutosavesRoutesAbsentWithoutService(t *testing.T) {
	e := newRREnv(t)
	e.noAuto = true
	h := e.server(t, rrEditor, true, 0)
	for _, m := range []string{http.MethodGet, http.MethodPost} {
		rrWant(t, e.do(h, rrEditor, m, raPath("posts", e.post, ""), `{}`, true), http.StatusNotFound, "rest_no_route")
	}
	rrWant(t, e.do(h, rrEditor, http.MethodGet, raPath("posts", e.post, "/1"), "", true), http.StatusNotFound, "rest_no_route")
	rec := e.do(h, rrEditor, http.MethodGet, "/wp-json/wp/v2/", "", true)
	if strings.Contains(rec.Body.String(), "autosaves") {
		t.Error("index lists autosave routes without the autosave service")
	}
	// Revision routes still work.
	rrList(t, e.do(h, rrEditor, http.MethodGet, rrPath("posts", e.post, ""), "", true))
}

func TestRESTAutosavesIndex(t *testing.T) {
	e := newRREnv(t)
	h := e.server(t, rrEditor, true, 0)
	for _, path := range []string{"/wp-json/", "/wp-json/wp/v2/"} {
		body := restIndexRoutes(t, e.do(h, rrEditor, http.MethodGet, path, "", true))
		for _, base := range []string{"posts", "pages", "handbook"} {
			coll := "/wp/v2/" + base + `/(?P<id>[\d]+)/autosaves`
			item := "/wp/v2/" + base + `/(?P<parent>[\d]+)/autosaves/(?P<id>[\d]+)`
			if m := body[coll]; len(m) != 2 || m[0] != http.MethodGet || m[1] != http.MethodPost {
				t.Errorf("%s %s methods = %v, want [GET POST]", path, coll, m)
			}
			if m := body[item]; len(m) != 1 || m[0] != http.MethodGet {
				t.Errorf("%s %s methods = %v, want [GET]", path, item, m)
			}
		}
	}
}

func TestRESTAutosavesResponseFilter(t *testing.T) {
	registerRESTResponseMarkerFilter()
	e := newRREnv(t)
	h := e.server(t, rrEditor, true, 0)
	aid := int64(rrObj(t, e.do(h, rrEditor, http.MethodPost, raPath("posts", e.post, ""), `{"title":"A"}`, true))["id"].(float64))
	for name, c := range map[string][2]string{
		"list":   {http.MethodGet, raPath("posts", e.post, "")},
		"item":   {http.MethodGet, raPath("posts", e.post, "/"+strconv.FormatInt(aid, 10))},
		"create": {http.MethodPost, raPath("posts", e.post, "")},
	} {
		req := restResponseFilterRequest(c[0], c[1])
		req.Host = "example.test"
		req.AddCookie(&http.Cookie{Name: "grimoire_session", Value: "anything"})
		req.Header.Set("X-CSRF-Token", "tok")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), restResponseFilterMarkerField) {
			t.Errorf("%s: status %d, body not filtered: %s", name, rec.Code, rec.Body.String())
		}
	}
}

// restIndexRoutes decodes an index response into route -> methods.
func restIndexRoutes(t *testing.T, rec *httptest.ResponseRecorder) map[string][]string {
	t.Helper()
	var body struct {
		Routes map[string]struct {
			Methods []string `json:"methods"`
		} `json:"routes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode index: %v", err)
	}
	out := make(map[string][]string, len(body.Routes))
	for k, v := range body.Routes {
		out[k] = v.Methods
	}
	return out
}
