package web_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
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
	"github.com/roboweaver/grimoire/internal/web"
)

// M24 task 13.3: GET /wp/v2/search. The registry is the site registry of the
// descriptor tests (public type handbook, non-public secret, public taxonomy
// topic).

type searchEnv struct {
	h   http.Handler
	ids map[string]int64
}

// newSearchRouter builds the live router with search wired (wire) or not, a
// seeded corpus, and a caller of the given role ("" is anonymous).
func newSearchRouter(t *testing.T, role string, wire bool) *searchEnv {
	t.Helper()
	return newSearchRouterWith(t, role, wire, false)
}

// newSearchRouterWith is newSearchRouter plus an optional settings service, for
// the OPTIONS tests that cover /settings.
func newSearchRouterWith(t *testing.T, role string, wire, settings bool) *searchEnv {
	t.Helper()
	ctx := t.Context()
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
	eng, err := render.Load(filepath.Join("..", "..", "themes"), "default")
	if err != nil {
		t.Fatalf("render.Load: %v", err)
	}
	st, err := routing.Parse("/%postname%/", "", "")
	if err != nil {
		t.Fatalf("routing.Parse: %v", err)
	}
	reg, err := registry.Build(siteConfig(), st)
	if err != nil {
		t.Fatalf("registry.Build: %v", err)
	}
	types, taxes := reg.Routes()
	st = st.WithCustomTypes(types, taxes)

	e := &searchEnv{ids: map[string]int64{}}
	day := func(d int) time.Time { return time.Date(2021, 1, d, 0, 0, 0, 0, time.UTC) }
	post := func(key, typ, status, title, slug, body string, d int, parent int64) {
		t.Helper()
		id, err := repos.PostWriter.Create(ctx, domain.Post{
			Author: 1, Date: day(d), Title: title, Slug: slug, Content: body, Type: typ,
			Status: status, CommentStatus: "open", ParentID: parent,
		})
		if err != nil {
			t.Fatalf("seed %s: %v", key, err)
		}
		e.ids[key] = id
	}
	post("alpha", "post", "publish", "Alpha zebra story", "alpha", "plain", 3, 0)
	post("bodyonly", "post", "publish", "Plain", "plain", "has zebra inside", 2, 0)
	post("docs", "page", "publish", "Handbook parent", "docs", "none", 1, 0)
	post("child", "page", "publish", "Zebra child", "child", "none", 4, e.ids["docs"])
	post("draft", "post", "draft", "zebra draft", "zd", "", 5, 0)
	post("private", "post", "private", "zebra private", "zp", "", 5, 0)
	post("future", "post", "future", "zebra future", "zf", "", 5, 0)
	post("protected", "post", "publish", "Zebra protected", "zpr", "", 6, 0)
	post("handbook", "handbook", "publish", "Zebra handbook", "hb", "", 7, 0)
	post("secret", "secret", "publish", "Zebra secret", "sec", "", 7, 0)
	post("wombat", "post", "publish", "Wombat only", "wombat", "", 8, 0)
	if _, err := repos.DB().ExecContext(ctx, "UPDATE wp_posts SET post_password = 'pw' WHERE "+`"ID" = `+strconv.FormatInt(e.ids["protected"], 10)); err != nil {
		t.Fatalf("protect: %v", err)
	}
	term := func(key, name, slug, tax string) {
		t.Helper()
		id, err := repos.TermWriter.Create(ctx, domain.Term{Name: name, Slug: slug, Taxonomy: tax})
		if err != nil {
			t.Fatalf("seed term %s: %v", key, err)
		}
		e.ids[key] = id
	}
	term("cat", "Zebra Cat", "zebra-cat", "category")
	term("tag", "Tagz", "zebra-tag", "post_tag")
	term("topic", "Zebra Topic", "zebra-topic", "topic")
	term("othercat", "Other", "other", "category")

	mapper := content.NewRESTMapper(repos.PostTerms, repos.PostMeta, repos.UserMeta, "wp_").
		WithPermalinks(st).WithRegistry(reg).WithPages(content.NewPageService(repos.PageReader, repos.Posts))
	fake := &fakeSessions{}
	if role != "" {
		fake.authPrincipal = auth.NewPrincipal(1, "u", strings.Split(role, "+"))
		fake.authSession = domain.Session{ID: "s1", UserID: 1, CSRFToken: "tok"}
	} else {
		fake.authErr = auth.ErrInvalidCredentials
	}
	adminSvc := content.NewAdminService(repos.AdminPosts, repos.PostWriter, repos.PostCounter, repos.UserCounter, repos.TermCounter, repos.Users)
	srv := web.NewServer(
		content.NewPostService(repos.Posts).WithCounter(repos.PostCounter).WithAuthors(repos.Users),
		content.NewTermService(repos.Terms, repos.Posts).WithHierarchy(repos.TermReader),
		content.NewOptionService(repos.Options),
		eng,
		nil,
	).WithPermalinks(st).
		WithAuth(fake, web.AuthConfig{}).
		WithAdmin(admin.Handler("/admin"), adminSvc).
		WithREST(mapper, repos.AdminPosts, repos.PostWriter, repos.Posts, repos.Media, repos.Users, 0).
		WithRegistry(reg, content.NewCustomPostService(repos.PostNodeReader, repos.Posts))
	if wire {
		srv = srv.WithRESTSearch(content.NewSearchService(repos.PostSearch, repos.TermReader, reg))
	}
	if settings {
		srv = srv.WithRESTSettings(content.NewSettingsService(repos.Options, repos.OptionWriter))
	}
	e.h = srv.Routes()
	return e
}

// get issues GET path, signed in when the router was built with a role.
func (e *searchEnv) get(path string, signedIn bool) *httptest.ResponseRecorder {
	return siteGet(e.h, path, signedIn)
}

type searchHit struct {
	ID      int64  `json:"id"`
	Title   string `json:"title"`
	URL     string `json:"url"`
	Type    string `json:"type"`
	Subtype string `json:"subtype"`
	Links   map[string][]struct {
		Href       string `json:"href"`
		Embeddable bool   `json:"embeddable"`
	} `json:"_links"`
}

func searchHits(t *testing.T, rec *httptest.ResponseRecorder) []searchHit {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var hits []searchHit
	if err := json.Unmarshal(rec.Body.Bytes(), &hits); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return hits
}

func hitIDs(hits []searchHit) []int64 {
	out := make([]int64, 0, len(hits))
	for _, h := range hits {
		out = append(out, h.ID)
	}
	return out
}

func TestRESTSearchPostResult(t *testing.T) {
	e := newSearchRouter(t, "", true)
	hits := searchHits(t, e.get("/wp-json/wp/v2/search?search=wombat", false))
	if len(hits) != 1 {
		t.Fatalf("hits = %v", hits)
	}
	h := hits[0]
	id := e.ids["wombat"]
	if h.ID != id || h.Title != "Wombat only" || h.Type != "post" || h.Subtype != "post" {
		t.Fatalf("hit = %+v", h)
	}
	if !strings.HasPrefix(h.URL, "http://example.test/") || !strings.Contains(h.URL, "wombat") {
		t.Errorf("url = %q, want an absolute canonical URL", h.URL)
	}
	self := h.Links["self"]
	if len(self) != 1 || self[0].Href != "http://example.test/wp-json/wp/v2/posts/"+strconv.FormatInt(id, 10) || !self[0].Embeddable {
		t.Errorf("self = %+v", self)
	}
	if a := h.Links["about"]; len(a) != 1 || a[0].Href != "http://example.test/wp-json/wp/v2/types/post" {
		t.Errorf("about = %+v", a)
	}
	if c := h.Links["collection"]; len(c) != 1 || c[0].Href != "http://example.test/wp-json/wp/v2/search" {
		t.Errorf("collection = %+v", c)
	}
	if strings.Contains(h.Title, "Protected") || strings.Contains(h.Title, "Private") {
		t.Errorf("title carries a status prefix: %q", h.Title)
	}
}

func TestRESTSearchURLsMatchItemLinks(t *testing.T) {
	e := newSearchRouter(t, "", true)
	hits := searchHits(t, e.get("/wp-json/wp/v2/search?search=zebra&per_page=50", false))
	byID := map[int64]searchHit{}
	for _, h := range hits {
		byID[h.ID] = h
	}
	link := func(path string) string {
		rec := e.get(path, false)
		var m struct {
			Link string `json:"link"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil || m.Link == "" {
			t.Fatalf("GET %s = %d %s", path, rec.Code, rec.Body.String())
		}
		return m.Link
	}
	child := byID[e.ids["child"]]
	if child.Subtype != "page" || child.URL != link("/wp-json/wp/v2/pages/"+strconv.FormatInt(e.ids["child"], 10)) || !strings.Contains(child.URL, "docs/child") {
		t.Errorf("nested page url = %q (subtype %q)", child.URL, child.Subtype)
	}
	hb := byID[e.ids["handbook"]]
	if hb.Subtype != "handbook" || hb.URL != link("/wp-json/wp/v2/handbook/"+strconv.FormatInt(e.ids["handbook"], 10)) {
		t.Errorf("handbook url = %q (subtype %q)", hb.URL, hb.Subtype)
	}
	if hb.Links["self"][0].Href != "http://example.test/wp-json/wp/v2/handbook/"+strconv.FormatInt(e.ids["handbook"], 10) {
		t.Errorf("handbook self = %+v", hb.Links["self"])
	}
	if hb.Links["about"][0].Href != "http://example.test/wp-json/wp/v2/types/handbook" {
		t.Errorf("handbook about = %+v", hb.Links["about"])
	}
	if _, ok := byID[e.ids["secret"]]; ok {
		t.Error("a non-public registered type was returned")
	}
}

func TestRESTSearchOnlyPublishedAndProtectedVisibility(t *testing.T) {
	anon := newSearchRouter(t, "", true)
	got := hitIDs(searchHits(t, anon.get("/wp-json/wp/v2/search?search=zebra&per_page=50", false)))
	for _, k := range []string{"draft", "private", "future", "protected", "secret"} {
		for _, id := range got {
			if id == anon.ids[k] {
				t.Errorf("anonymous search returned %s (%d)", k, id)
			}
		}
	}
	sub := newSearchRouter(t, "subscriber", true)
	hits := searchHits(t, sub.get("/wp-json/wp/v2/search?search=zebra&per_page=50", true))
	var found bool
	for _, h := range hits {
		switch h.ID {
		case sub.ids["draft"], sub.ids["private"], sub.ids["future"], sub.ids["secret"]:
			t.Errorf("signed-in search returned a non-public row %d", h.ID)
		case sub.ids["protected"]:
			found = true
			if h.Title != "Zebra protected" || h.URL == "" {
				t.Errorf("protected hit = %+v", h)
			}
		}
	}
	if !found {
		t.Error("a signed-in caller did not get the protected row")
	}
}

func TestRESTSearchFilters(t *testing.T) {
	e := newSearchRouter(t, "", true)
	ids := func(q string) []int64 {
		return hitIDs(searchHits(t, e.get("/wp-json/wp/v2/search?"+q, false)))
	}
	if got := ids("search=zebra&subtype=page"); !reflect.DeepEqual(got, []int64{e.ids["child"]}) {
		t.Errorf("subtype=page = %v", got)
	}
	if got := ids("search=zebra&subtype=page,handbook"); !reflect.DeepEqual(got, []int64{e.ids["handbook"], e.ids["child"]}) {
		t.Errorf("subtype=page,handbook = %v", got)
	}
	if got := ids("search=zebra&subtype=page&subtype=handbook"); len(got) != 2 {
		t.Errorf("repeated subtype = %v", got)
	}
	inc := strconv.FormatInt(e.ids["alpha"], 10)
	if got := ids("search=zebra&include=" + inc); !reflect.DeepEqual(got, []int64{e.ids["alpha"]}) {
		t.Errorf("include = %v", got)
	}
	if got := ids("search=zebra&per_page=50&exclude=" + inc); idsContain(got, e.ids["alpha"]) || len(got) == 0 {
		t.Errorf("exclude = %v", got)
	}
	if got := ids("search=zebra%20-story&per_page=50"); idsContain(got, e.ids["alpha"]) || !idsContain(got, e.ids["bodyonly"]) {
		t.Errorf("-story = %v", got)
	}
	if got := ids("search=story"); !reflect.DeepEqual(got, []int64{e.ids["alpha"]}) {
		t.Errorf("story = %v", got)
	}
}

func idsContain(ids []int64, id int64) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

func TestRESTSearchRelevance(t *testing.T) {
	e := newSearchRouter(t, "", true)
	got := hitIDs(searchHits(t, e.get("/wp-json/wp/v2/search?search=zebra&subtype=post", false)))
	// Title match (alpha, newer than nothing else titled) before the content-only match.
	if !reflect.DeepEqual(got, []int64{e.ids["alpha"], e.ids["bodyonly"]}) {
		t.Errorf("order = %v", got)
	}
}

func TestRESTSearchBadParams(t *testing.T) {
	e := newSearchRouter(t, "", true)
	for _, q := range []string{"subtype=nope", "type=nope", "context=edit", "include=abc", "exclude=1,x"} {
		rec := e.get("/wp-json/wp/v2/search?search=zebra&"+q, false)
		if code := siteErrCode(t, rec, http.StatusBadRequest); code != "rest_invalid_param" {
			t.Errorf("%s: code = %q", q, code)
		}
	}
}

func TestRESTSearchPaging(t *testing.T) {
	e := newSearchRouter(t, "", true)
	rec := e.get("/wp-json/wp/v2/search?search=zebra&per_page=1&page=2", false)
	hits := searchHits(t, rec)
	total, _ := strconv.Atoi(rec.Header().Get("X-WP-Total"))
	pages, _ := strconv.Atoi(rec.Header().Get("X-WP-TotalPages"))
	if len(hits) != 1 || total < 3 || pages != total {
		t.Fatalf("hits=%d total=%d pages=%d", len(hits), total, pages)
	}
	link := strings.Join(rec.Header().Values("Link"), ", ")
	if !strings.Contains(link, `rel="prev"`) || !strings.Contains(link, `rel="next"`) {
		t.Errorf("Link = %q", link)
	}
	first := e.get("/wp-json/wp/v2/search?search=zebra&per_page=1&page=1", false)
	if l := strings.Join(first.Header().Values("Link"), ", "); strings.Contains(l, `rel="prev"`) || !strings.Contains(l, `rel="next"`) {
		t.Errorf("page 1 Link = %q", l)
	}
	last := e.get("/wp-json/wp/v2/search?search=zebra&per_page=1&page="+strconv.Itoa(pages), false)
	if l := strings.Join(last.Header().Values("Link"), ", "); !strings.Contains(l, `rel="prev"`) || strings.Contains(l, `rel="next"`) {
		t.Errorf("last page Link = %q", l)
	}
	bad := e.get("/wp-json/wp/v2/search?search=zebra&per_page=1&page=99", false)
	if code := siteErrCode(t, bad, http.StatusBadRequest); code != "rest_search_invalid_page_number" {
		t.Errorf("page=99 code = %q", code)
	}
}

func TestRESTSearchNoMatch(t *testing.T) {
	e := newSearchRouter(t, "", true)
	rec := e.get("/wp-json/wp/v2/search?search=nomatchatall&page=3", false)
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-WP-Total") != "0" || rec.Header().Get("X-WP-TotalPages") != "0" {
		t.Errorf("headers = %v", rec.Header())
	}
}

func TestRESTSearchTerms(t *testing.T) {
	e := newSearchRouter(t, "", true)
	rec := e.get("/wp-json/wp/v2/search?type=term&search=zebra", false)
	hits := searchHits(t, rec)
	// Ordered by name: "Tagz" (slug zebra-tag), "Zebra Cat", "Zebra Topic".
	want := []int64{e.ids["tag"], e.ids["cat"], e.ids["topic"]}
	if !reflect.DeepEqual(hitIDs(hits), want) {
		t.Fatalf("ids = %v, want %v", hitIDs(hits), want)
	}
	if rec.Header().Get("X-WP-Total") != "3" {
		t.Errorf("X-WP-Total = %q", rec.Header().Get("X-WP-Total"))
	}
	byType := map[int64]searchHit{}
	for _, h := range hits {
		byType[h.ID] = h
		if h.Subtype != "" {
			t.Errorf("term hit %d has subtype %q, WordPress sends none", h.ID, h.Subtype)
		}
	}
	for id, tax := range map[int64]string{e.ids["cat"]: "category", e.ids["tag"]: "post_tag", e.ids["topic"]: "topic"} {
		if byType[id].Type != tax {
			t.Errorf("term %d type = %q, want taxonomy %q", id, byType[id].Type, tax)
		}
	}
	// The raw JSON carries no subtype key at all.
	if strings.Contains(rec.Body.String(), `"subtype"`) {
		t.Errorf("term body has a subtype key: %s", rec.Body.String())
	}
	cat := byType[e.ids["cat"]]
	if cat.Title != "Zebra Cat" || !strings.HasPrefix(cat.URL, "http://example.test/") || !strings.Contains(cat.URL, "zebra-cat") {
		t.Errorf("category hit = %+v", cat)
	}
	if got := cat.Links["self"][0].Href; got != "http://example.test/wp-json/wp/v2/categories/"+strconv.FormatInt(e.ids["cat"], 10) {
		t.Errorf("category self = %q", got)
	}
	if got := byType[e.ids["tag"]].Links["self"][0].Href; got != "http://example.test/wp-json/wp/v2/tags/"+strconv.FormatInt(e.ids["tag"], 10) {
		t.Errorf("tag self = %q", got)
	}
	topic := byType[e.ids["topic"]]
	if topic.Links["self"][0].Href != "http://example.test/wp-json/wp/v2/topics/"+strconv.FormatInt(e.ids["topic"], 10) {
		t.Errorf("topic hit = %+v", topic)
	}
	if topic.Links["about"][0].Href != "http://example.test/wp-json/wp/v2/taxonomies/topic" {
		t.Errorf("topic about = %+v", topic.Links["about"])
	}
	if got := hitIDs(searchHits(t, e.get("/wp-json/wp/v2/search?type=term&search=zebra&subtype=category", false))); !reflect.DeepEqual(got, []int64{e.ids["cat"]}) {
		t.Errorf("subtype=category = %v", got)
	}
	if code := siteErrCode(t, e.get("/wp-json/wp/v2/search?type=term&subtype=page", false), http.StatusBadRequest); code != "rest_invalid_param" {
		t.Errorf("post subtype on terms: %q", code)
	}
}

func TestRESTSearchPostFormatIsEmpty(t *testing.T) {
	e := newSearchRouter(t, "", true)
	rec := e.get("/wp-json/wp/v2/search?type=post-format&search=aside", false)
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-WP-Total") != "0" || rec.Header().Get("X-WP-TotalPages") != "0" {
		t.Errorf("headers = %v", rec.Header())
	}
}

func TestRESTSearchFields(t *testing.T) {
	e := newSearchRouter(t, "", true)
	var raw []map[string]any
	rec := e.get("/wp-json/wp/v2/search?search=wombat&_fields=id,title", false)
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil || len(raw) != 1 {
		t.Fatalf("decode: %v %s", err, rec.Body.String())
	}
	if len(raw[0]) != 2 || raw[0]["id"] == nil || raw[0]["title"] == nil {
		t.Errorf("_fields kept %v", siteKeys(raw[0]))
	}
	rec = e.get("/wp-json/wp/v2/search?search=wombat&context=embed", false)
	if rec.Code != http.StatusOK {
		t.Errorf("context=embed = %d", rec.Code)
	}
}

func TestRESTSearchIndexListsRouteOnlyWhenWired(t *testing.T) {
	routes := func(e *searchEnv) map[string]any {
		m := siteObject(t, e.get("/wp-json/wp/v2/", false), http.StatusOK)
		return m["routes"].(map[string]any)
	}
	if _, ok := routes(newSearchRouter(t, "", true))["/wp/v2/search"]; !ok {
		t.Error("wired: /wp/v2/search missing from the index")
	}
	off := newSearchRouter(t, "", false)
	if _, ok := routes(off)["/wp/v2/search"]; ok {
		t.Error("unwired: /wp/v2/search listed")
	}
	if code := siteErrCode(t, off.get("/wp-json/wp/v2/search?search=x", false), http.StatusNotFound); code != "rest_no_route" {
		t.Errorf("unwired code = %q", code)
	}
}
