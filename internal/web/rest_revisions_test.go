package web_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/roboweaver/grimoire/internal/admin"
	"github.com/roboweaver/grimoire/internal/auth"
	"github.com/roboweaver/grimoire/internal/config"
	"github.com/roboweaver/grimoire/internal/content"
	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/roboweaver/grimoire/internal/registry"
	"github.com/roboweaver/grimoire/internal/render"
	"github.com/roboweaver/grimoire/internal/routing"
	"github.com/roboweaver/grimoire/internal/storage"
	"github.com/roboweaver/grimoire/internal/storage/migrate"
	"github.com/roboweaver/grimoire/internal/storage/storagetest"
	"github.com/roboweaver/grimoire/internal/web"
)

// M25 PR 2 (Req 7-9, 12): GET /{posts,pages,handbook}/{id}/revisions,
// GET .../revisions/{rev} and DELETE .../revisions/{rev}?force=true. Every
// test drives the real router over a seeded SQLite store.

type rrEnv struct {
	repos *storage.Repositories
	reg   *registry.Registry
	st    routing.Structure
	cfg   config.DatabaseConfig

	post    int64 // published post by user 1
	draft   int64 // draft post by user 1
	other   int64 // draft post by user 2
	page    int64 // published page by user 1
	hand    int64 // published handbook by user 1
	child   int64 // page whose post_parent is post
	seq     int
	nowBase time.Time
	noAuto  bool // server() wires WithRESTRevisions without the autosave service
}

// rrActor describes who calls.
type rrActor struct {
	name string
	p    *auth.Principal
}

func rrPrincipal(id int64, keys ...string) rrActor {
	p := auth.NewPrincipal(id, "u"+strconv.FormatInt(id, 10), keys)
	return rrActor{name: strings.Join(keys, "+"), p: &p}
}

var (
	rrAnon       = rrActor{name: "anon"}
	rrSubscriber = rrPrincipal(99, auth.RoleSubscriber)
	rrAuthor1    = rrPrincipal(1, auth.RoleAuthor)
	rrEditor     = rrPrincipal(5, auth.RoleEditor, "edit_handbooks", "edit_others_handbooks", "edit_published_handbooks", "delete_handbooks", "delete_others_handbooks", "delete_published_handbooks")
	rrContrib1   = rrPrincipal(1, "edit_posts")
)

func newRREnv(t *testing.T) *rrEnv {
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
	st, err := routing.Parse("/%postname%/", "", "")
	if err != nil {
		t.Fatalf("routing.Parse: %v", err)
	}
	yes := true
	reg, err := registry.Build(config.ContentConfig{PostTypes: []config.PostTypeConfig{
		{Name: "handbook", Public: &yes, Slug: "handbook", RESTBase: "handbook", Hierarchical: true, CapabilityType: "handbook"},
	}}, st)
	if err != nil {
		t.Fatalf("registry.Build: %v", err)
	}
	types, taxes := reg.Routes()
	e := &rrEnv{repos: repos, reg: reg, st: st.WithCustomTypes(types, taxes), cfg: cfg, nowBase: time.Date(2024, 3, 1, 12, 0, 0, 0, time.UTC)}
	mk := func(typ, slug, status string, author, parent int64) int64 {
		t.Helper()
		id, err := repos.PostWriter.Create(ctx, domain.Post{
			Author: author, Date: e.nowBase, Content: "<p>body " + slug + "</p>", Title: "T-" + slug,
			Status: status, Slug: slug, Type: typ, CommentStatus: "closed", ParentID: parent,
		})
		if err != nil {
			t.Fatalf("create %s/%s: %v", typ, slug, err)
		}
		return id
	}
	e.post = mk("post", "rr-post", "publish", 1, 0)
	e.draft = mk("post", "rr-draft", "draft", 1, 0)
	e.other = mk("post", "rr-other", "draft", 2, 0)
	e.page = mk("page", "rr-page", "publish", 1, 0)
	e.hand = mk("handbook", "rr-hand", "publish", 1, 0)
	e.child = mk("page", "rr-child", "publish", 1, e.post)
	return e
}

// server builds the router for actor. withRev wires WithRESTRevisions;
// perPageMax is the rest.per_page_max (0 = default).
func (e *rrEnv) server(t *testing.T, actor rrActor, withRev bool, perPageMax int) http.Handler {
	t.Helper()
	repos := e.repos
	fake := &fakeSessions{}
	if actor.p != nil {
		fake = &fakeSessions{authPrincipal: *actor.p, authSession: domain.Session{ID: "s1", UserID: actor.p.UserID, CSRFToken: "tok"}}
	}
	eng, err := render.Load(filepath.Join("..", "..", "themes"), "default")
	if err != nil {
		t.Fatalf("render.Load: %v", err)
	}
	adminSvc := content.NewAdminService(repos.AdminPosts, repos.PostWriter, repos.PostCounter, repos.UserCounter, repos.TermCounter, repos.Users)
	mapper := content.NewRESTMapper(repos.PostTerms, repos.PostMeta, repos.UserMeta, e.cfg.TablePrefix).WithPermalinks(e.st).WithRegistry(e.reg)
	rw := content.NewRevisionWriteService(repos.Revisions, repos.PostWriter, -1,
		content.WithRevisionRegistry(e.reg), content.WithRevisionBrowser(repos.RevisionBrowser))
	autoSvc := content.NewAutosaveService(repos.Revisions, repos.PostWriter,
		content.WithAutosaveRegistry(e.reg), content.WithAutosaveBrowser(repos.RevisionBrowser))
	pw := content.NewPostWriteService(repos.PostWriter,
		content.WithRevisionSnapshotter(rw),
		content.WithPostRegistry(e.reg),
		content.WithPostNodeReader(repos.PostNodeReader),
		content.WithTermDetacher(repos.PostTermsWriter),
		content.WithPostDependentsPurger(repos.PostDependents),
	)
	ap := &auth.ApplicationPasswords{Users: repos.Users, Meta: repos.UserMeta, Prefix: e.cfg.TablePrefix}
	srv := web.NewServer(
		content.NewPostService(repos.Posts).WithCounter(repos.PostCounter).WithAuthors(repos.Users),
		content.NewTermService(repos.Terms, repos.Posts).WithHierarchy(repos.TermReader),
		content.NewOptionService(repos.Options),
		eng,
		nil,
	).WithPermalinks(e.st).
		WithAuth(fake, web.AuthConfig{}).
		WithAdmin(admin.Handler("/admin"), adminSvc).
		WithREST(mapper, repos.AdminPosts, repos.PostWriter, repos.Posts, repos.Media, repos.Users, perPageMax).
		WithApplicationPasswords(ap, false, "").
		WithRegistry(e.reg, content.NewCustomPostService(repos.PostNodeReader, repos.Posts)).
		WithAdminWrites(pw, nil, nil, nil).
		WithAdminRevisions(rw, autoSvc)
	if withRev {
		if e.noAuto {
			srv = srv.WithRESTRevisions(rw, nil)
		} else {
			srv = srv.WithRESTRevisions(rw, autoSvc)
		}
	}
	return srv.Routes()
}

func (e *rrEnv) do(h http.Handler, actor rrActor, method, path, body string, csrf bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Host = "example.test"
	req.Header.Set("Content-Type", "application/json")
	if actor.p != nil {
		req.AddCookie(&http.Cookie{Name: "grimoire_session", Value: "anything"})
		if csrf {
			req.Header.Set("X-CSRF-Token", "tok")
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// get is a GET as actor on a fresh router.
func (e *rrEnv) get(t *testing.T, actor rrActor, path string) *httptest.ResponseRecorder {
	t.Helper()
	return e.do(e.server(t, actor, true, 0), actor, http.MethodGet, path, "", true)
}

// rev creates a revision of parent and stamps its title, content, excerpt and
// dates. date is "2006-01-02 15:04:05".
func (e *rrEnv) rev(t *testing.T, parent int64, title, body, excerpt, date string, autosave bool) int64 {
	t.Helper()
	ctx := context.Background()
	id, err := e.repos.Revisions.CreateRevision(ctx, parent, 1, domain.Post{Title: title, Content: body, Excerpt: excerpt}, autosave)
	if err != nil {
		t.Fatalf("CreateRevision: %v", err)
	}
	if _, err := e.repos.DB().ExecContext(ctx,
		"UPDATE wp_posts SET post_date = ?, post_date_gmt = ?, post_modified = ?, post_modified_gmt = ? WHERE ID = ?",
		date, date, date, date, id); err != nil {
		t.Fatalf("stamp revision: %v", err)
	}
	return id
}

func (e *rrEnv) count(t *testing.T, q string, args ...any) int {
	t.Helper()
	var n int
	if err := e.repos.DB().QueryRowContext(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatalf("count %q: %v", q, err)
	}
	return n
}

func rrList(t *testing.T, rec *httptest.ResponseRecorder) []map[string]any {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var out []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode list %q: %v", rec.Body.String(), err)
	}
	return out
}

func rrObj(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return out
}

func rrIDs(items []map[string]any) []int64 {
	ids := make([]int64, len(items))
	for i, it := range items {
		ids[i] = int64(it["id"].(float64))
	}
	return ids
}

func rrEq(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func rrWant(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d: %s", rec.Code, status, rec.Body.String())
	}
	if code != "" {
		if got := decodeRESTErrCode(t, rec); got != code {
			t.Fatalf("error code = %q, want %q", got, code)
		}
	}
}

func rrPath(base string, parent int64, tail string) string {
	return "/wp-json/wp/v2/" + base + "/" + strconv.FormatInt(parent, 10) + "/revisions" + tail
}

func (e *rrEnv) parentOf(base string) int64 {
	switch base {
	case "posts":
		return e.post
	case "pages":
		return e.page
	}
	return e.hand
}

func TestRESTRevisionsEmptyThenPut(t *testing.T) {
	e := newRREnv(t)
	for _, base := range []string{"posts", "pages", "handbook"} {
		t.Run(base, func(t *testing.T) {
			parent := e.parentOf(base)
			h := e.server(t, rrEditor, true, 0)
			rec := e.do(h, rrEditor, http.MethodGet, rrPath(base, parent, ""), "", true)
			if got := rrList(t, rec); len(got) != 0 {
				t.Fatalf("list before edit = %v, want empty", got)
			}
			if rec.Header().Get("X-WP-Total") != "0" || rec.Header().Get("X-WP-TotalPages") != "0" {
				t.Fatalf("headers total=%q pages=%q, want 0 and 0", rec.Header().Get("X-WP-Total"), rec.Header().Get("X-WP-TotalPages"))
			}
			put := e.do(h, rrEditor, http.MethodPut, "/wp-json/wp/v2/"+base+"/"+strconv.FormatInt(parent, 10), `{"title":"Edited `+base+`"}`, true)
			if put.Code != http.StatusOK {
				t.Fatalf("PUT = %d: %s", put.Code, put.Body.String())
			}
			rec = e.do(h, rrEditor, http.MethodGet, rrPath(base, parent, ""), "", true)
			got := rrList(t, rec)
			if len(got) != 1 {
				t.Fatalf("list after edit has %d entries, want 1: %s", len(got), rec.Body.String())
			}
			if int64(got[0]["parent"].(float64)) != parent {
				t.Fatalf("parent = %v, want %d", got[0]["parent"], parent)
			}
			if rec.Header().Get("X-WP-Total") != "1" || rec.Header().Get("X-WP-TotalPages") != "1" {
				t.Fatalf("headers total=%q pages=%q, want 1 and 1", rec.Header().Get("X-WP-Total"), rec.Header().Get("X-WP-TotalPages"))
			}
		})
	}
}

func TestRESTRevisionsListOrderAndFilters(t *testing.T) {
	e := newRREnv(t)
	r1 := e.rev(t, e.post, "Banana", "<p>first yellow</p>", "", "2024-05-01 10:00:00", false)
	r2 := e.rev(t, e.post, "Cherry", "<p>second red</p>", "", "2024-05-02 10:00:00", false)
	r3 := e.rev(t, e.post, "Apple", "<p>third green</p>", "", "2024-05-03 10:00:00", false)
	a1 := e.rev(t, e.post, "Autosave", "<p>auto</p>", "", "2024-05-04 10:00:00", true)
	e.rev(t, e.page, "Other parent", "<p>x</p>", "", "2024-05-05 10:00:00", false)
	h := e.server(t, rrEditor, true, 0)
	list := func(q string) *httptest.ResponseRecorder {
		return e.do(h, rrEditor, http.MethodGet, rrPath("posts", e.post, "")+q, "", true)
	}
	ids := func(q string) []int64 { return rrIDs(rrList(t, list(q))) }
	iq := strconv.FormatInt

	cases := []struct {
		name  string
		query string
		want  []int64
	}{
		{"default date desc, autosave excluded", "", []int64{r3, r2, r1}},
		{"order asc", "?order=asc", []int64{r1, r2, r3}},
		{"orderby id", "?orderby=id", []int64{r3, r2, r1}},
		{"orderby id asc", "?orderby=id&order=asc", []int64{r1, r2, r3}},
		{"orderby slug asc", "?orderby=slug&order=asc", []int64{r1, r2, r3}},
		{"orderby title asc", "?orderby=title&order=asc", []int64{r3, r1, r2}},
		{"orderby include", "?orderby=include&include=" + iq(r2, 10) + "," + iq(r3, 10) + "," + iq(r1, 10), []int64{r2, r3, r1}},
		{"include", "?include=" + iq(r1, 10) + "," + iq(r3, 10), []int64{r3, r1}},
		{"include autosave id is not listed", "?include=" + iq(a1, 10), []int64{}},
		{"exclude", "?exclude=" + iq(r3, 10), []int64{r2, r1}},
		{"offset", "?offset=1", []int64{r2, r1}},
		{"search title", "?search=cherry", []int64{r2}},
		{"search content", "?search=GREEN", []int64{r3}},
		{"relevance with search orders as date", "?orderby=relevance&search=p", []int64{r3, r2, r1}},
		{"per_page", "?per_page=2", []int64{r3, r2}},
		{"page 2", "?per_page=2&page=2", []int64{r1}},
		{"page beyond the last", "?per_page=2&page=99", []int64{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := ids(c.query); !rrEq(got, c.want) {
				t.Fatalf("ids = %v, want %v", got, c.want)
			}
		})
	}

	rec := list("")
	if rec.Header().Get("X-WP-Total") != "3" || rec.Header().Get("X-WP-TotalPages") != "1" {
		t.Fatalf("no per_page headers total=%q pages=%q, want 3 and 1", rec.Header().Get("X-WP-Total"), rec.Header().Get("X-WP-TotalPages"))
	}
	rec = list("?per_page=2")
	if rec.Header().Get("X-WP-Total") != "3" || rec.Header().Get("X-WP-TotalPages") != "2" {
		t.Fatalf("per_page=2 headers total=%q pages=%q, want 3 and 2", rec.Header().Get("X-WP-Total"), rec.Header().Get("X-WP-TotalPages"))
	}
	if rec.Header().Get("Link") != "" {
		t.Fatalf("Link header = %q, want none", rec.Header().Get("Link"))
	}

	rrWant(t, list("?orderby=include"), http.StatusBadRequest, "rest_orderby_include_missing_include")
	rrWant(t, list("?orderby=relevance"), http.StatusBadRequest, "rest_no_search_term_defined")
	rrWant(t, list("?context=bogus"), http.StatusBadRequest, "rest_invalid_param")
}

func TestRESTRevisionsPerPageClamped(t *testing.T) {
	e := newRREnv(t)
	for i := 1; i <= 3; i++ {
		e.rev(t, e.post, "R"+strconv.Itoa(i), "<p>x</p>", "", "2024-05-0"+strconv.Itoa(i)+" 10:00:00", false)
	}
	h := e.server(t, rrEditor, true, 2)
	rec := e.do(h, rrEditor, http.MethodGet, rrPath("posts", e.post, "?per_page=50"), "", true)
	if got := rrList(t, rec); len(got) != 2 {
		t.Fatalf("len = %d, want 2 (clamped to rest.per_page_max)", len(got))
	}
	if rec.Header().Get("X-WP-TotalPages") != "2" {
		t.Fatalf("TotalPages = %q, want 2", rec.Header().Get("X-WP-TotalPages"))
	}
}

func TestRESTRevisionsListAccess(t *testing.T) {
	e := newRREnv(t)
	e.rev(t, e.post, "R", "<p>x</p>", "", "2024-05-01 10:00:00", false)
	e.rev(t, e.draft, "R", "<p>x</p>", "", "2024-05-01 10:00:00", false)
	e.rev(t, e.other, "R", "<p>x</p>", "", "2024-05-01 10:00:00", false)
	e.rev(t, e.hand, "R", "<p>x</p>", "", "2024-05-01 10:00:00", false)
	cases := []struct {
		name   string
		actor  rrActor
		path   string
		status int
		code   string
	}{
		{"anonymous", rrAnon, rrPath("posts", e.post, ""), 401, "rest_cannot_read"},
		{"subscriber", rrSubscriber, rrPath("posts", e.post, ""), 403, "rest_cannot_read"},
		{"author on someone else's post", rrAuthor1, rrPath("posts", e.other, ""), 403, "rest_cannot_read"},
		{"author on own draft", rrAuthor1, rrPath("posts", e.draft, ""), 200, ""},
		{"author on own published post", rrAuthor1, rrPath("posts", e.post, ""), 200, ""},
		{"editor", rrEditor, rrPath("posts", e.other, ""), 200, ""},
		{"author without handbook caps", rrAuthor1, rrPath("handbook", e.hand, ""), 403, "rest_cannot_read"},
		{"editor with handbook caps", rrEditor, rrPath("handbook", e.hand, ""), 200, ""},
		{"missing parent is 404 before 401", rrAnon, rrPath("posts", 987654, ""), 404, "rest_post_invalid_parent"},
		{"page id on posts route", rrEditor, rrPath("posts", e.page, ""), 404, "rest_post_invalid_parent"},
		{"post id on pages route", rrEditor, rrPath("pages", e.post, ""), 404, "rest_post_invalid_parent"},
		{"post id on handbook route", rrEditor, rrPath("handbook", e.post, ""), 404, "rest_post_invalid_parent"},
		{"zero parent", rrEditor, "/wp-json/wp/v2/posts/0/revisions", 404, "rest_post_invalid_parent"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rrWant(t, e.get(t, c.actor, c.path), c.status, c.code)
		})
	}
}

func TestRESTRevisionsItemShape(t *testing.T) {
	e := newRREnv(t)
	rid := e.rev(t, e.post, "Rev <b>Title</b>", "<!-- wp:paragraph --><p>hello</p><!-- /wp:paragraph -->", "short", "2024-05-01 10:00:00", false)
	empty := e.rev(t, e.post, "No excerpt", "<p>x</p>", "", "2024-05-02 10:00:00", false)
	item := func(id int64, q string) string { return rrPath("posts", e.post, "/"+strconv.FormatInt(id, 10)+q) }

	view := rrObj(t, e.get(t, rrEditor, item(rid, "")))
	for _, k := range []string{"author", "date", "date_gmt", "id", "modified", "modified_gmt", "parent", "slug", "guid", "title", "content", "excerpt", "meta", "_links"} {
		if _, ok := view[k]; !ok {
			t.Errorf("view lacks %q: %v", k, view)
		}
	}
	if view["date"] != "2024-05-01T10:00:00" || view["date_gmt"] != "2024-05-01T10:00:00" {
		t.Errorf("date = %v, date_gmt = %v", view["date"], view["date_gmt"])
	}
	if int64(view["parent"].(float64)) != e.post {
		t.Errorf("parent = %v, want %d", view["parent"], e.post)
	}
	if m, ok := view["meta"].(map[string]any); !ok || len(m) != 0 {
		t.Errorf("meta = %#v, want {}", view["meta"])
	}
	title := view["title"].(map[string]any)
	if title["rendered"] != "Rev <b>Title</b>" || title["raw"] != nil {
		t.Errorf("view title = %v", title)
	}
	body := view["content"].(map[string]any)
	if body["rendered"] != "<p>hello</p>" || body["raw"] != nil {
		t.Errorf("view content = %v (block comments must be stripped, no raw)", body)
	}
	if ex := view["excerpt"].(map[string]any); ex["rendered"] != "<p>short</p>" || ex["raw"] != nil {
		t.Errorf("view excerpt = %v", ex)
	}
	links := view["_links"].(map[string]any)
	if len(links) != 1 {
		t.Errorf("_links keys = %v, want only parent", links)
	}
	parentLinks, _ := links["parent"].([]any)
	if len(parentLinks) != 1 || parentLinks[0].(map[string]any)["href"] != "http://example.test/wp-json/wp/v2/posts/"+strconv.FormatInt(e.post, 10) {
		t.Errorf("parent link = %v", links["parent"])
	}

	edit := rrObj(t, e.get(t, rrEditor, item(rid, "?context=edit")))
	if edit["title"].(map[string]any)["raw"] != "Rev <b>Title</b>" ||
		edit["content"].(map[string]any)["raw"] != "<!-- wp:paragraph --><p>hello</p><!-- /wp:paragraph -->" ||
		edit["excerpt"].(map[string]any)["raw"] != "short" {
		t.Errorf("edit raw fields = %v", edit)
	}
	if _, ok := edit["guid"].(map[string]any)["raw"]; !ok {
		t.Errorf("edit guid lacks raw: %v", edit["guid"])
	}

	emptyEdit := rrObj(t, e.get(t, rrEditor, item(empty, "")))
	if ex := emptyEdit["excerpt"].(map[string]any); ex["rendered"] != "" {
		t.Errorf("empty excerpt rendered = %q, want empty", ex["rendered"])
	}

	embed := rrObj(t, e.get(t, rrEditor, item(rid, "?context=embed")))
	want := map[string]bool{"author": true, "date": true, "id": true, "parent": true, "slug": true, "title": true, "content": true, "excerpt": true, "_links": true}
	for k := range embed {
		if !want[k] {
			t.Errorf("embed has unexpected key %q", k)
		}
	}
	for k := range want {
		if k != "_links" {
			if _, ok := embed[k]; !ok {
				t.Errorf("embed lacks %q", k)
			}
		}
	}

	fields := rrObj(t, e.get(t, rrEditor, item(rid, "?_fields=id,slug")))
	if len(fields) != 2 || fields["id"] == nil || fields["slug"] == nil {
		t.Errorf("_fields=id,slug gave %v", fields)
	}
	rrWant(t, e.get(t, rrEditor, item(rid, "?context=bogus")), http.StatusBadRequest, "rest_invalid_param")

	// The list shape is the same objects.
	list := rrList(t, e.get(t, rrEditor, rrPath("posts", e.post, "?context=edit")))
	if len(list) != 2 || list[0]["title"].(map[string]any)["raw"] == nil {
		t.Errorf("list edit = %v", list)
	}
}

// A stored date that was never set (grimoire's 1970-01-01 column default; the
// driver cannot scan WordPress's 0000-00-00, which no post route can read)
// prints null. A true zero time is covered in internal/content.
func TestRESTRevisionsZeroDatePrintsNull(t *testing.T) {
	e := newRREnv(t)
	rid := e.rev(t, e.post, "Zero", "<p>x</p>", "", "2024-05-01 10:00:00", false)
	if _, err := e.repos.DB().ExecContext(context.Background(),
		"UPDATE wp_posts SET post_date_gmt = ?, post_modified_gmt = ? WHERE ID = ?", "1970-01-01 00:00:00", "1970-01-01 00:00:00", rid); err != nil {
		t.Fatalf("zero dates: %v", err)
	}
	got := rrObj(t, e.get(t, rrEditor, rrPath("posts", e.post, "/"+strconv.FormatInt(rid, 10))))
	if got["date_gmt"] != nil || got["modified_gmt"] != nil {
		t.Errorf("date_gmt = %v, modified_gmt = %v, want null", got["date_gmt"], got["modified_gmt"])
	}
	if got["date"] == nil {
		t.Errorf("date = nil, want a value")
	}
}

func TestRESTRevisionsItemErrors(t *testing.T) {
	e := newRREnv(t)
	rid := e.rev(t, e.post, "R", "<p>x</p>", "", "2024-05-01 10:00:00", false)
	auto := e.rev(t, e.post, "Auto", "<p>a</p>", "", "2024-05-02 10:00:00", true)
	foreign := e.rev(t, e.page, "Foreign", "<p>f</p>", "", "2024-05-03 10:00:00", false)
	p := func(id int64) string { return rrPath("posts", e.post, "/"+strconv.FormatInt(id, 10)) }
	cases := []struct {
		name   string
		actor  rrActor
		path   string
		status int
		code   string
	}{
		{"real revision", rrEditor, p(rid), 200, ""},
		{"autosave id is readable", rrEditor, p(auto), 200, ""},
		{"child page id", rrEditor, p(e.child), 404, "rest_post_invalid_id"},
		{"missing id", rrEditor, p(987654), 404, "rest_post_invalid_id"},
		{"the parent itself", rrEditor, p(e.post), 404, "rest_post_invalid_id"},
		{"revision of another parent", rrEditor, p(foreign), 404, "rest_revision_parent_id_mismatch"},
		{"anonymous", rrAnon, p(rid), 401, "rest_cannot_read"},
		{"subscriber", rrSubscriber, p(rid), 403, "rest_cannot_read"},
		{"missing parent before 401", rrAnon, rrPath("posts", 987654, "/"+strconv.FormatInt(rid, 10)), 404, "rest_post_invalid_parent"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rrWant(t, e.get(t, c.actor, c.path), c.status, c.code)
		})
	}
	rec := e.get(t, rrEditor, p(foreign))
	var body struct {
		Message string `json:"message"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if want := `The revision does not belong to the specified parent with id of "` + strconv.FormatInt(e.post, 10) + `"`; body.Message != want {
		t.Errorf("message = %q, want %q", body.Message, want)
	}
}

func TestRESTRevisionsDelete(t *testing.T) {
	e := newRREnv(t)
	rid := e.rev(t, e.post, "Doomed", "<p>x</p>", "ex", "2024-05-01 10:00:00", false)
	keep := e.rev(t, e.post, "Kept", "<p>y</p>", "", "2024-05-02 10:00:00", false)
	auto := e.rev(t, e.post, "Auto", "<p>a</p>", "", "2024-05-03 10:00:00", true)
	foreign := e.rev(t, e.page, "Foreign", "<p>f</p>", "", "2024-05-04 10:00:00", false)
	if _, err := e.repos.DB().ExecContext(context.Background(),
		"INSERT INTO wp_postmeta (post_id, meta_key, meta_value) VALUES (?, ?, ?)", rid, "_k", "v"); err != nil {
		t.Fatalf("seed postmeta: %v", err)
	}
	h := e.server(t, rrEditor, true, 0)
	del := func(actor rrActor, hh http.Handler, id int64, q string, csrf bool) *httptest.ResponseRecorder {
		return e.do(hh, actor, http.MethodDelete, rrPath("posts", e.post, "/"+strconv.FormatInt(id, 10)+q), "", csrf)
	}
	rows := func(id int64) int { return e.count(t, "SELECT COUNT(*) FROM wp_posts WHERE ID = ?", id) }
	parentModified := func() string {
		var s string
		if err := e.repos.DB().QueryRowContext(context.Background(), "SELECT post_modified FROM wp_posts WHERE ID = ?", e.post).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := parentModified()

	t.Run("without force is 501 and deletes nothing", func(t *testing.T) {
		rrWant(t, del(rrEditor, h, rid, "", true), http.StatusNotImplemented, "rest_trash_not_supported")
		rrWant(t, del(rrEditor, h, rid, "?force=false", true), http.StatusNotImplemented, "rest_trash_not_supported")
		if rows(rid) != 1 {
			t.Fatal("revision was deleted without force")
		}
	})
	t.Run("order of checks", func(t *testing.T) {
		rrWant(t, e.do(h, rrAnon, http.MethodDelete, rrPath("posts", 987654, "/"+strconv.FormatInt(rid, 10)+"?force=true"), "", true), http.StatusNotFound, "rest_post_invalid_parent")
		rrWant(t, e.do(e.server(t, rrAnon, true, 0), rrAnon, http.MethodDelete, rrPath("posts", e.post, "/"+strconv.FormatInt(rid, 10)+"?force=true"), "", true), http.StatusUnauthorized, "rest_cannot_delete")
		sub := e.server(t, rrSubscriber, true, 0)
		rrWant(t, del(rrSubscriber, sub, rid, "?force=true", true), http.StatusForbidden, "rest_cannot_delete")
		rrWant(t, del(rrEditor, h, 987654, "?force=true", true), http.StatusNotFound, "rest_post_invalid_id")
		rrWant(t, del(rrEditor, h, e.child, "?force=true", true), http.StatusNotFound, "rest_post_invalid_id")
		rrWant(t, del(rrEditor, h, foreign, "?force=true", true), http.StatusNotFound, "rest_revision_parent_id_mismatch")
		if rows(foreign) != 1 || rows(e.child) != 1 {
			t.Fatal("a foreign row was deleted")
		}
	})
	t.Run("contributor who can edit but not delete", func(t *testing.T) {
		// user 1 owns the draft; edit_posts without delete_posts.
		dr := e.rev(t, e.draft, "Draft rev", "<p>d</p>", "", "2024-05-01 10:00:00", false)
		c := e.server(t, rrContrib1, true, 0)
		rrWant(t, e.do(c, rrContrib1, http.MethodGet, rrPath("posts", e.draft, ""), "", true), http.StatusOK, "")
		rrWant(t, e.do(c, rrContrib1, http.MethodDelete, rrPath("posts", e.draft, "/"+strconv.FormatInt(dr, 10)+"?force=true"), "", true), http.StatusForbidden, "rest_cannot_delete")
		if rows(dr) != 1 {
			t.Fatal("revision deleted by a caller without delete rights")
		}
	})
	t.Run("session without CSRF token", func(t *testing.T) {
		rrWant(t, del(rrEditor, h, rid, "?force=true", false), http.StatusForbidden, "rest_forbidden")
		if rows(rid) != 1 {
			t.Fatal("revision deleted without CSRF token")
		}
	})
	t.Run("force deletes the row and its postmeta", func(t *testing.T) {
		rec := del(rrEditor, h, rid, "?force=true", true)
		env := rrObj(t, rec)
		if env["deleted"] != true {
			t.Fatalf("deleted = %v: %v", env["deleted"], env)
		}
		prev, _ := env["previous"].(map[string]any)
		if prev["id"] == nil || prev["title"].(map[string]any)["raw"] != "Doomed" {
			t.Fatalf("previous = %v, want the edit-context revision", prev)
		}
		if rows(rid) != 0 || e.count(t, "SELECT COUNT(*) FROM wp_postmeta WHERE post_id = ?", rid) != 0 {
			t.Fatal("row or postmeta still present")
		}
		if rows(keep) != 1 || rows(e.post) != 1 {
			t.Fatal("another row was touched")
		}
		if parentModified() != before {
			t.Fatal("parent post_modified changed")
		}
		rrWant(t, del(rrEditor, h, rid, "?force=true", true), http.StatusNotFound, "rest_post_invalid_id")
	})
	t.Run("an autosave row can be deleted", func(t *testing.T) {
		rrObj(t, del(rrEditor, h, auto, "?force=1", true))
		if rows(auto) != 0 {
			t.Fatal("autosave still present")
		}
	})
	t.Run("POST PUT PATCH on the item and PUT PATCH DELETE on the collection are 501", func(t *testing.T) {
		item := rrPath("posts", e.post, "/"+strconv.FormatInt(keep, 10))
		for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodPatch} {
			rrWant(t, e.do(h, rrEditor, m, item, `{}`, true), http.StatusNotImplemented, "")
		}
		for _, m := range []string{http.MethodPut, http.MethodPatch, http.MethodDelete} {
			rrWant(t, e.do(h, rrEditor, m, rrPath("posts", e.post, ""), `{}`, true), http.StatusNotImplemented, "")
		}
		if rows(keep) != 1 {
			t.Fatal("revision removed")
		}
	})
}

func TestRESTRevisionsDeleteHandbookAndPage(t *testing.T) {
	e := newRREnv(t)
	for _, base := range []string{"pages", "handbook"} {
		parent := e.parentOf(base)
		rid := e.rev(t, parent, "R", "<p>x</p>", "", "2024-05-01 10:00:00", false)
		h := e.server(t, rrEditor, true, 0)
		rec := e.do(h, rrEditor, http.MethodDelete, rrPath(base, parent, "/"+strconv.FormatInt(rid, 10)+"?force=true"), "", true)
		if rrObj(t, rec)["deleted"] != true {
			t.Fatalf("%s: not deleted: %s", base, rec.Body.String())
		}
		if e.count(t, "SELECT COUNT(*) FROM wp_posts WHERE ID = ?", rid) != 0 {
			t.Fatalf("%s: row still present", base)
		}
	}
	// A page ID on /posts/{id}/revisions/{rev} never reaches the page's revisions.
	prid := e.rev(t, e.page, "R", "<p>x</p>", "", "2024-05-01 10:00:00", false)
	rrWant(t, e.get(t, rrEditor, rrPath("posts", e.page, "/"+strconv.FormatInt(prid, 10))), http.StatusNotFound, "rest_post_invalid_parent")
}

func TestRESTRevisionsDeletingPostRemovesRevisions(t *testing.T) {
	e := newRREnv(t)
	e.rev(t, e.draft, "R", "<p>x</p>", "", "2024-05-01 10:00:00", false)
	h := e.server(t, rrEditor, true, 0)
	rec := e.do(h, rrEditor, http.MethodDelete, "/wp-json/wp/v2/posts/"+strconv.FormatInt(e.draft, 10)+"?force=true", "", true)
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE post = %d: %s", rec.Code, rec.Body.String())
	}
	if n := e.count(t, "SELECT COUNT(*) FROM wp_posts WHERE post_type = 'revision' AND post_parent = ?", e.draft); n != 0 {
		t.Fatalf("%d revisions remain after the parent was deleted", n)
	}
}

func TestRESTRevisionsRoutesAbsentWithoutService(t *testing.T) {
	e := newRREnv(t)
	rid := e.rev(t, e.post, "R", "<p>x</p>", "", "2024-05-01 10:00:00", false)
	h := e.server(t, rrEditor, false, 0)
	for _, c := range []struct{ method, path string }{
		{http.MethodGet, rrPath("posts", e.post, "")},
		{http.MethodGet, rrPath("posts", e.post, "/"+strconv.FormatInt(rid, 10))},
		{http.MethodDelete, rrPath("posts", e.post, "/"+strconv.FormatInt(rid, 10)+"?force=true")},
	} {
		rrWant(t, e.do(h, rrEditor, c.method, c.path, "", true), http.StatusNotFound, "rest_no_route")
	}
	if e.count(t, "SELECT COUNT(*) FROM wp_posts WHERE ID = ?", rid) != 1 {
		t.Fatal("revision deleted")
	}
	var idx struct {
		Routes map[string]any `json:"routes"`
	}
	rec := e.do(h, rrEditor, http.MethodGet, "/wp-json/wp/v2/", "", true)
	_ = json.Unmarshal(rec.Body.Bytes(), &idx)
	for route := range idx.Routes {
		if strings.Contains(route, "revisions") {
			t.Errorf("index lists %q without the revision service", route)
		}
	}
}

func TestRESTRevisionsIndex(t *testing.T) {
	e := newRREnv(t)
	h := e.server(t, rrEditor, true, 0)
	for _, path := range []string{"/wp-json/", "/wp-json/wp/v2/"} {
		var body struct {
			Routes map[string]struct {
				Methods []string `json:"methods"`
			} `json:"routes"`
		}
		rec := e.do(h, rrEditor, http.MethodGet, path, "", true)
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s decode: %v", path, err)
		}
		for _, base := range []string{"posts", "pages", "handbook"} {
			coll := "/wp/v2/" + base + `/(?P<parent>[\d]+)/revisions`
			item := coll + `/(?P<id>[\d]+)`
			if m := body.Routes[coll].Methods; len(m) != 1 || m[0] != http.MethodGet {
				t.Errorf("%s %s methods = %v, want [GET]", path, coll, m)
			}
			if m := body.Routes[item].Methods; len(m) != 2 || m[0] != http.MethodGet || m[1] != http.MethodDelete {
				t.Errorf("%s %s methods = %v, want [GET DELETE]", path, item, m)
			}
		}
	}
}

func TestRESTRevisionsResponseFilter(t *testing.T) {
	registerRESTResponseMarkerFilter()
	e := newRREnv(t)
	rid := e.rev(t, e.post, "R", "<p>x</p>", "", "2024-05-01 10:00:00", false)
	h := e.server(t, rrEditor, true, 0)
	marked := func(method, path string) string {
		req := restResponseFilterRequest(method, path)
		req.Host = "example.test"
		req.AddCookie(&http.Cookie{Name: "grimoire_session", Value: "anything"})
		req.Header.Set("X-CSRF-Token", "tok")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s = %d: %s", method, path, rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	for name, body := range map[string]string{
		"list":   marked(http.MethodGet, rrPath("posts", e.post, "")),
		"item":   marked(http.MethodGet, rrPath("posts", e.post, "/"+strconv.FormatInt(rid, 10))),
		"delete": marked(http.MethodDelete, rrPath("posts", e.post, "/"+strconv.FormatInt(rid, 10)+"?force=true")),
	} {
		if !strings.Contains(body, restResponseFilterMarkerField) {
			t.Errorf("%s response not filtered: %s", name, body)
		}
	}
}
