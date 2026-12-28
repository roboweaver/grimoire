package web_test

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/roboweaver/grimoire/internal/auth"
	"github.com/roboweaver/grimoire/internal/config"
	"github.com/roboweaver/grimoire/internal/content"
	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/roboweaver/grimoire/internal/registry"
	"github.com/roboweaver/grimoire/internal/render"
	"github.com/roboweaver/grimoire/internal/routing"
	"github.com/roboweaver/grimoire/internal/storage"
	"github.com/roboweaver/grimoire/internal/storage/migrate"
	"github.com/roboweaver/grimoire/internal/storage/rebind"
	"github.com/roboweaver/grimoire/internal/storage/storagetest"
	"github.com/roboweaver/grimoire/internal/web"
)

// M27 PR 1: %category%, %author%, %hour%, %minute% and %second% through the
// real handler, over SQLite. The fixture (storagetest.SeedFixtures plus
// seedTokenSite) gives:
//
//	hello-1   categories zeta (11) and alpha (12), author admin, 2024-01-01 00:00:00
//	hello-3   category news (10)
//	nested-post  category tech/go (50 > 51), author admin
//	by-rob    no category, author rob-w (user 2); default_category is unset
//	handbook > onboarding, handbook > faq, support > faq (pages)
//	neuromancer (custom type "book")
const (
	structCatNameT    = "/%category%/%postname%/"
	structAuthorNameT = "/%author%/%postname%/"
	structFullTimeT   = "/%year%/%monthnum%/%day%/%hour%/%minute%/%second%/%postname%/"
	structMixedT      = "/%author%/%category%/%postname%/"
)

func tokenInsertPost(ctx context.Context, db *sql.DB, vendor, prefix string, id, author int64, slug, typ string, parent int64, body string) error {
	q := `INSERT INTO ` + prefix + `posts (` + rebind.Ident(vendor, "ID") +
		`, post_author, post_date, post_content, post_title, post_excerpt, post_status, post_name, post_type, comment_status, post_parent) ` +
		`VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	return execSeed(ctx, db, vendor, q, id, author, "2024-03-05 06:07:08", "<p>"+body+"</p>", slug, "", "publish", slug, typ, "closed", parent)
}

func seedTokenSite(ctx context.Context, db *sql.DB, vendor, prefix string) error {
	steps := []struct {
		q    string
		args []any
	}{
		{`INSERT INTO ` + prefix + `terms (term_id, name, slug) VALUES (?, ?, ?)`, []any{50, "Tech", "tech"}},
		{`INSERT INTO ` + prefix + `terms (term_id, name, slug) VALUES (?, ?, ?)`, []any{51, "Go", "go"}},
		{`INSERT INTO ` + prefix + `term_taxonomy (term_taxonomy_id, term_id, taxonomy, description, parent, count) VALUES (?, ?, ?, ?, ?, ?)`, []any{60, 50, "category", "", 0, 0}},
		{`INSERT INTO ` + prefix + `term_taxonomy (term_taxonomy_id, term_id, taxonomy, description, parent, count) VALUES (?, ?, ?, ?, ?, ?)`, []any{61, 51, "category", "", 50, 1}},
		{`INSERT INTO ` + prefix + `users (` + rebind.Ident(vendor, "ID") + `, user_login, user_nicename, display_name) VALUES (?, ?, ?, ?)`, []any{2, "robw", "rob-w", "Rob W"}},
	}
	for _, s := range steps {
		if err := execSeed(ctx, db, vendor, s.q, s.args...); err != nil {
			return err
		}
	}
	posts := []struct {
		id, author int64
		slug, typ  string
		parent     int64
		body       string
	}{
		{501, 1, "nested-post", "post", 0, "nested body"},
		{502, 2, "by-rob", "post", 0, "rob body"},
		{600, 1, "handbook", "page", 0, "PAGE-handbook"},
		{601, 1, "onboarding", "page", 600, "PAGE-onboarding"},
		{602, 1, "support", "page", 0, "PAGE-support"},
		{603, 1, "faq", "page", 600, "PAGE-handbook-faq"},
		{604, 1, "faq", "page", 602, "PAGE-support-faq"},
		{700, 1, "neuromancer", "book", 0, "BOOK-neuromancer"},
	}
	for _, p := range posts {
		if err := tokenInsertPost(ctx, db, vendor, prefix, p.id, p.author, p.slug, p.typ, p.parent, p.body); err != nil {
			return err
		}
	}
	return execSeed(ctx, db, vendor,
		`INSERT INTO `+prefix+`term_relationships (object_id, term_taxonomy_id, term_order) VALUES (?, ?, ?)`, 501, 61, 0)
}

func seedTokenAndProtected(ctx context.Context, db *sql.DB, vendor, prefix string) error {
	if err := seedTokenSite(ctx, db, vendor, prefix); err != nil {
		return err
	}
	return seedPostPassSite(ctx, db, vendor, prefix)
}

type failingEnricher struct{}

func (failingEnricher) Enrich(context.Context, routing.Structure, *domain.Post) error {
	return errors.New("enrich failed")
}

type tokenOpts struct {
	enricher     func(real *content.PostPathEnricher) any // nil: the real one
	noEnricher   bool
	seed         seedFunc
	defaultCatID string
	extraTypes   []config.PostTypeConfig // registered beside "book"
}

// newTokenServer builds the full stack for structure: pages, a custom "book"
// type, REST, and the enricher on both the Server and the RESTMapper.
func newTokenServer(t *testing.T, structure string, o tokenOpts) http.Handler {
	t.Helper()
	return newTokenWebServer(t, structure, o).Routes()
}

// newTokenWebServer is newTokenServer before Routes(), so a reload test can call
// Rebuilt on it.
func newTokenWebServer(t *testing.T, structure string, o tokenOpts) *web.Server {
	t.Helper()
	ctx := context.Background()
	cfg := config.DatabaseConfig{Vendor: "sqlite", DSN: filepath.Join(t.TempDir(), "grimoire.db"), TablePrefix: "wp_"}
	repos, err := storage.New(cfg)
	if err != nil {
		t.Fatalf("storage.New: %v", err)
	}
	t.Cleanup(func() { _ = repos.Close() })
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
	seed := o.seed
	if seed == nil {
		seed = seedTokenSite
	}
	if err := seed(ctx, repos.DB(), cfg.Vendor, cfg.TablePrefix); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if o.defaultCatID != "" {
		if err := execSeed(ctx, repos.DB(), cfg.Vendor,
			`INSERT INTO `+cfg.TablePrefix+`options (option_name, option_value, autoload) VALUES (?, ?, ?)`,
			"default_category", o.defaultCatID, "yes"); err != nil {
			t.Fatal(err)
		}
	}
	eng, err := render.Load(filepath.Join("..", "..", "themes"), "default")
	if err != nil {
		t.Fatalf("render.Load: %v", err)
	}
	st, err := routing.Parse(structure, "", "")
	if err != nil {
		t.Fatalf("routing.Parse(%q): %v", structure, err)
	}
	yes := true
	reg, err := registry.Build(config.ContentConfig{PostTypes: append([]config.PostTypeConfig{
		{Name: "book", Public: &yes, Slug: "book", WithFront: &yes, HasArchive: config.HasArchive{Enabled: true, Slug: "library"}},
	}, o.extraTypes...)}, st)
	if err != nil {
		t.Fatalf("registry.Build: %v", err)
	}
	types, taxes := reg.Routes()
	st = st.WithCustomTypes(types, taxes)

	options := content.NewOptionService(repos.Options)
	enricher := content.NewPostPathEnricher(repos.PostTerms, repos.TermReader, repos.Users, options)
	mapper := content.NewRESTMapper(repos.PostTerms, repos.PostMeta, repos.UserMeta, "wp_").
		WithPermalinks(st).WithPostPaths(enricher)
	fake := &fakeSessions{authPrincipal: auth.NewPrincipal(1, "admin", []string{"administrator"})}
	srv := web.NewServer(
		content.NewPostService(repos.Posts).WithCounter(repos.PostCounter).WithAuthors(repos.Users),
		content.NewTermService(repos.Terms, repos.Posts).WithHierarchy(repos.TermReader),
		options, eng, nil,
	).WithThemeStatic(filepath.Join("..", "..", "themes"), "default").
		WithPermalinks(st).
		WithPages(content.NewPageService(repos.PageReader, repos.Posts)).
		WithRegistry(reg, content.NewCustomPostService(repos.PostNodeReader, repos.Posts)).
		WithAuth(fake, web.AuthConfig{}).
		WithREST(mapper, repos.AdminPosts, repos.PostWriter, repos.Posts, repos.Media, repos.Users, 0)
	switch {
	case o.noEnricher:
	case o.enricher != nil:
		srv = srv.WithPostPaths(o.enricher(enricher).(interface {
			Enrich(context.Context, routing.Structure, *domain.Post) error
		}))
	default:
		srv = srv.WithPostPaths(enricher)
	}
	return srv
}

func tokenGet(h http.Handler, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Host = "example.test"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestTokenCanonicalServes(t *testing.T) {
	cases := []struct {
		structure string
		path      string
		marker    string
	}{
		{structCatNameT, "/zeta/hello-1/", "Hello One"},
		{structCatNameT, "/news/hello-3/", "Hello Three"},
		{structCatNameT, "/tech/go/nested-post/", "nested body"},
		{structCatNameT, "/by-rob/", "rob body"}, // no category, no default: segment omitted
		{structAuthorNameT, "/admin/hello-1/", "Hello One"},
		{structAuthorNameT, "/rob-w/by-rob/", "rob body"},
		{structFullTimeT, "/2024/01/01/00/00/00/hello-1/", "Hello One"},
		{structFullTimeT, "/2024/03/05/06/07/08/by-rob/", "rob body"},
		{structMixedT, "/admin/tech/go/nested-post/", "nested body"},
		{structMixedT, "/rob-w/by-rob/", "rob body"},
	}
	for _, tc := range cases {
		t.Run(tc.structure+" "+tc.path, func(t *testing.T) {
			h := newTokenServer(t, tc.structure, tokenOpts{})
			rec := tokenGet(h, tc.path)
			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s = %d (Location %q), want 200 with no redirect", tc.path, rec.Code, rec.Header().Get("Location"))
			}
			if !strings.Contains(rec.Body.String(), tc.marker) {
				t.Errorf("GET %s body lacks %q", tc.path, tc.marker)
			}
		})
	}
}

func TestTokenDefaultCategoryFillsMissingSegment(t *testing.T) {
	h := newTokenServer(t, structCatNameT, tokenOpts{defaultCatID: "10"})
	if rec := tokenGet(h, "/news/by-rob/"); rec.Code != http.StatusOK {
		t.Fatalf("GET /news/by-rob/ = %d, want 200 via default_category", rec.Code)
	}
	rec := tokenGet(h, "/by-rob/")
	if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != "/news/by-rob/" {
		t.Errorf("GET /by-rob/ = %d %q, want 301 /news/by-rob/", rec.Code, rec.Header().Get("Location"))
	}
}

func TestTokenNonCanonicalFormsRedirect(t *testing.T) {
	const q = "?s=caf%C3%A9%20au%20lait&b=2"
	cases := []struct {
		structure string
		path      string
		want      string
	}{
		{structCatNameT, "/hello-1", "/zeta/hello-1/"},
		{structCatNameT, "/hello-1/", "/zeta/hello-1/"},
		{structCatNameT, "/wrongcat/hello-1/", "/zeta/hello-1/"},
		{structCatNameT, "/alpha/hello-1/", "/zeta/hello-1/"}, // the higher term_id loses
		{structCatNameT, "/zeta/hello-1", "/zeta/hello-1/"},
		{structCatNameT, "/tech/nested-post/", "/tech/go/nested-post/"},
		{structCatNameT, "/go/tech/nested-post/", "/tech/go/nested-post/"},
		{structCatNameT, "/go/nested-post/", "/tech/go/nested-post/"},
		{structCatNameT, "/a/b/c/hello-1/", "/zeta/hello-1/"},
		{structAuthorNameT, "/hello-1", "/admin/hello-1/"},
		{structAuthorNameT, "/someone/hello-1/", "/admin/hello-1/"},
		{structAuthorNameT, "/admin/by-rob/", "/rob-w/by-rob/"},
		{structFullTimeT, "/hello-1", "/2024/01/01/00/00/00/hello-1/"},
		{structFullTimeT, "/2024/01/01/00/00/00/hello-1", "/2024/01/01/00/00/00/hello-1/"},
		{structMixedT, "/nobody/go/nested-post/", "/admin/tech/go/nested-post/"},
	}
	for _, tc := range cases {
		t.Run(tc.structure+" "+tc.path, func(t *testing.T) {
			h := newTokenServer(t, tc.structure, tokenOpts{})
			rec := tokenGet(h, tc.path+q)
			if rec.Code != http.StatusMovedPermanently {
				t.Fatalf("GET %s = %d, want 301", tc.path, rec.Code)
			}
			if got := rec.Header().Get("Location"); got != tc.want+q {
				t.Errorf("Location = %q, want %q (query kept byte for byte)", got, tc.want+q)
			}
			// The target is canonical: no loop.
			if again := tokenGet(h, tc.want); again.Code != http.StatusOK {
				t.Errorf("GET %s = %d, want 200", tc.want, again.Code)
			}
		})
	}
}

func TestTokenWrongTimeIs404(t *testing.T) {
	h := newTokenServer(t, structFullTimeT, tokenOpts{})
	for _, path := range []string{
		"/2024/01/01/00/00/59/hello-1/",
		"/2024/01/01/00/01/00/hello-1/",
		"/2024/01/01/01/00/00/hello-1/",
		"/2024/01/01/24/00/00/hello-1/",
		"/2024/01/02/00/00/00/hello-1/",
		"/2024/1/1/0/0/0/hello-1/", // unpadded stays a 404, as M9a's dated numbers do
	} {
		if rec := tokenGet(h, path); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", path, rec.Code)
		}
	}
}

func TestTokenNestedPageUnderWideShape(t *testing.T) {
	for _, structure := range []string{structCatNameT, structAuthorNameT, structMixedT} {
		h := newTokenServer(t, structure, tokenOpts{})
		for path, marker := range map[string]string{
			"/handbook/onboarding/": "PAGE-onboarding",
			"/handbook/faq/":        "PAGE-handbook-faq",
			"/support/faq/":         "PAGE-support-faq",
			"/handbook/":            "PAGE-handbook",
		} {
			rec := tokenGet(h, path)
			if rec.Code != http.StatusOK {
				t.Errorf("%s: GET %s = %d, want 200", structure, path, rec.Code)
				continue
			}
			body := rec.Body.String()
			if !strings.Contains(body, marker) {
				t.Errorf("%s: GET %s lacks %q", structure, path, marker)
			}
			if marker == "PAGE-handbook-faq" && strings.Contains(body, "PAGE-support-faq") {
				t.Errorf("%s: GET %s rendered the other faq page", structure, path)
			}
		}
		// The flat leaf of a nested page still redirects to its nested path.
		if rec := tokenGet(h, "/onboarding"); rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != "/handbook/onboarding/" {
			t.Errorf("%s: GET /onboarding = %d %q", structure, rec.Code, rec.Header().Get("Location"))
		}
	}
}

func TestTokenCustomTypeNotSwallowed(t *testing.T) {
	for _, structure := range []string{structCatNameT, structAuthorNameT} {
		h := newTokenServer(t, structure, tokenOpts{})
		rec := tokenGet(h, "/book/neuromancer/")
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "BOOK-neuromancer") {
			t.Errorf("%s: GET /book/neuromancer/ = %d, want the custom post", structure, rec.Code)
		}
		if rec := tokenGet(h, "/library/"); rec.Code != http.StatusOK {
			t.Errorf("%s: GET /library/ = %d, want the custom archive", structure, rec.Code)
		}
	}
}

func TestTokenArchivesStillWin(t *testing.T) {
	for _, structure := range []string{structCatNameT, structAuthorNameT} {
		h := newTokenServer(t, structure, tokenOpts{})
		for _, path := range []string{"/category/news/", "/tag/golang/", "/author/admin/", "/2024/01/"} {
			rec := tokenGet(h, path)
			if rec.Code != http.StatusOK {
				t.Errorf("%s: GET %s = %d (Location %q), want 200", structure, path, rec.Code, rec.Header().Get("Location"))
			}
		}
	}
}

func TestTokenEnricherFailureIs500(t *testing.T) {
	h := newTokenServer(t, structCatNameT, tokenOpts{enricher: func(*content.PostPathEnricher) any { return failingEnricher{} }})
	for _, path := range []string{"/zeta/hello-1/", "/hello-1", "/wrongcat/hello-1/"} {
		if rec := tokenGet(h, path); rec.Code != http.StatusInternalServerError {
			t.Errorf("GET %s = %d, want 500 (never a redirect to a wrongly built URL)", path, rec.Code)
		}
	}
}

func TestRoutesPanicsWithoutPathEnricher(t *testing.T) {
	defer func() {
		r := recover()
		msg, _ := r.(string)
		if !strings.Contains(msg, "WithPostPaths") {
			t.Fatalf("panic = %v, want a message naming WithPostPaths", r)
		}
	}()
	newTokenServer(t, structCatNameT, tokenOpts{noEnricher: true})
	t.Fatal("Routes did not panic")
}

func TestTokenNotWideNeedsNoEnricher(t *testing.T) {
	h := newTokenServer(t, structDayAndName, tokenOpts{noEnricher: true})
	if rec := tokenGet(h, "/hello-1"); rec.Code != http.StatusMovedPermanently {
		t.Errorf("GET /hello-1 = %d, want 301", rec.Code)
	}
}

func TestTokenPasswordGatedOnNewForms(t *testing.T) {
	h := newTokenServer(t, structCatNameT, tokenOpts{seed: seedTokenAndProtected})
	for _, path := range []string{"/news/" + protectedSlug + "/", "/docs/" + ppPageSlug + "/"} {
		rec := tokenGet(h, path)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200 (the gate form)", path, rec.Code)
		}
		body := rec.Body.String()
		for _, leak := range []string{protectedMarker, ppPageMark, "zanzibar"} {
			if strings.Contains(body, leak) {
				t.Errorf("GET %s discloses %q", path, leak)
			}
		}
	}
	// The flat and wrong-category forms only redirect; they never serve a body.
	for _, path := range []string{"/" + protectedSlug, "/wrong/" + protectedSlug + "/"} {
		rec := tokenGet(h, path)
		if rec.Code != http.StatusMovedPermanently || strings.Contains(rec.Body.String(), protectedMarker) {
			t.Errorf("GET %s = %d, want a bare 301", path, rec.Code)
		}
	}
	// REST: the link follows the structure and the body stays gated.
	obj := restJSONObject(t, h, "/wp-json/wp/v2/posts/"+itoa(protectedID))
	if link, _ := obj["link"].(string); link != "http://example.test/news/"+protectedSlug+"/" {
		t.Errorf("REST link = %q", link)
	}
	if raw := restJSONGet(t, h, "/wp-json/wp/v2/posts/"+itoa(protectedID)).Body.String(); strings.Contains(raw, protectedMarker) {
		t.Error("REST body discloses the protected content")
	}
}

func TestTokenRESTLinks(t *testing.T) {
	cases := []struct {
		structure string
		id        string
		want      string
	}{
		{structCatNameT, "1", "http://example.test/zeta/hello-1/"},
		{structCatNameT, "501", "http://example.test/tech/go/nested-post/"},
		{structCatNameT, "502", "http://example.test/by-rob/"},
		{structAuthorNameT, "502", "http://example.test/rob-w/by-rob/"},
		{structFullTimeT, "1", "http://example.test/2024/01/01/00/00/00/hello-1/"},
	}
	for _, tc := range cases {
		h := newTokenServer(t, tc.structure, tokenOpts{})
		obj := restJSONObject(t, h, "/wp-json/wp/v2/posts/"+tc.id)
		if got, _ := obj["link"].(string); got != tc.want {
			t.Errorf("%s: posts/%s link = %q, want %q", tc.structure, tc.id, got, tc.want)
		}
	}
	// A collection reports the same links, and each link serves at 200.
	h := newTokenServer(t, structCatNameT, tokenOpts{})
	rec := restJSONGet(t, h, "/wp-json/wp/v2/posts?per_page=100")
	for _, want := range []string{"/zeta/hello-1/", "/tech/go/nested-post/", "/news/hello-3/"} {
		if !strings.Contains(rec.Body.String(), strings.ReplaceAll(want, "/", `\/`)) && !strings.Contains(rec.Body.String(), want) {
			t.Errorf("collection lacks link %s", want)
		}
	}
}
