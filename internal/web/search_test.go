package web_test

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/roboweaver/grimoire/internal/auth"
	"github.com/roboweaver/grimoire/internal/config"
	"github.com/roboweaver/grimoire/internal/content"
	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/roboweaver/grimoire/internal/render"
	"github.com/roboweaver/grimoire/internal/routing"
	"github.com/roboweaver/grimoire/internal/storage"
	"github.com/roboweaver/grimoire/internal/storage/migrate"
	"github.com/roboweaver/grimoire/internal/storage/rebind"
	"github.com/roboweaver/grimoire/internal/storage/storagetest"
	"github.com/roboweaver/grimoire/internal/web"
)

// seedSearchSite adds twelve "Quokka Report" posts (two pages of results), a
// "Quokka Guide" page and the protected post of postpass_test.go (words
// "zanzibar quokkaquux frobnicate"). "Zebra Solo" is the only "zebra" row.
func seedSearchSite(ctx context.Context, db *sql.DB, vendor, prefix string) error {
	if err := seedProtectedPost(ctx, db, vendor, prefix); err != nil {
		return err
	}
	ins := `INSERT INTO ` + prefix + `posts (` + rebind.Ident(vendor, "ID") +
		`, post_author, post_date, post_content, post_title, post_excerpt, post_status, post_name, post_type, comment_status) ` +
		`VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	for i := 1; i <= 12; i++ {
		if err := execSeed(ctx, db, vendor, ins, 700+i, 1, fmt.Sprintf("2024-03-%02d 00:00:00", i),
			"<p>body</p>", fmt.Sprintf("Quokka Report %02d", i), "", "publish", fmt.Sprintf("quokka-report-%02d", i), "post", "closed"); err != nil {
			return err
		}
	}
	if err := execSeed(ctx, db, vendor, ins, 720, 1, "2024-03-20 00:00:00", "<p>guide</p>", "Quokka Guide", "", "publish", "quokka-guide", "page", "closed"); err != nil {
		return err
	}
	return execSeed(ctx, db, vendor, ins, 721, 1, "2024-03-21 00:00:00", "<p>solo</p>", "Zebra Solo", "", "publish", "zebra-solo", "post", "closed")
}

type searchOpts struct {
	structure string
	noSearch  bool     // omit WithFrontSearch
	dropTmpl  []string // theme templates removed from a temp copy of the default theme
	sessions  *fakeSessions
}

func newSearchServer(t *testing.T, o searchOpts) http.Handler {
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
		t.Fatal(err)
	}
	if _, err := migrate.Apply(ctx, repos.DB(), migFS, cfg.Vendor, cfg.TablePrefix); err != nil {
		t.Fatal(err)
	}
	if err := storagetest.SeedFixtures(ctx, repos.DB(), cfg.Vendor, cfg.TablePrefix); err != nil {
		t.Fatal(err)
	}
	if err := seedSearchSite(ctx, repos.DB(), cfg.Vendor, cfg.TablePrefix); err != nil {
		t.Fatal(err)
	}
	themes := filepath.Join("..", "..", "themes")
	if len(o.dropTmpl) > 0 {
		themes = t.TempDir()
		if err := os.CopyFS(filepath.Join(themes, "default"), os.DirFS(filepath.Join("..", "..", "themes", "default"))); err != nil {
			t.Fatal(err)
		}
		for _, n := range o.dropTmpl {
			if err := os.Remove(filepath.Join(themes, "default", "templates", n)); err != nil {
				t.Fatal(err)
			}
		}
	}
	eng, err := render.Load(themes, "default")
	if err != nil {
		t.Fatalf("render.Load: %v", err)
	}
	st, err := routing.Parse(o.structure, "", "")
	if err != nil {
		t.Fatal(err)
	}
	srv := web.NewServer(
		content.NewPostService(repos.Posts).WithCounter(repos.PostCounter).WithAuthors(repos.Users),
		content.NewTermService(repos.Terms, repos.Posts).WithHierarchy(repos.TermReader),
		content.NewOptionService(repos.Options),
		eng, nil,
	).WithThemeStatic(filepath.Join("..", "..", "themes"), "default").WithPermalinks(st)
	if !o.noSearch {
		srv = srv.WithFrontSearch(content.NewSearchService(repos.PostSearch, repos.TermReader, nil))
	}
	if o.sessions != nil {
		srv = srv.WithAuth(o.sessions, web.AuthConfig{})
	}
	return srv.Routes()
}

func countOf(body, sub string) int { return strings.Count(body, sub) }

func TestFrontSearchMatch(t *testing.T) {
	h := newSearchServer(t, searchOpts{})
	rec := get(t, h, "/?s=zebra")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Zebra Solo") || strings.Contains(body, "Quokka Report") {
		t.Errorf("zebra search lists the wrong rows:\n%s", body)
	}
	if !strings.Contains(body, "Search results for: zebra") {
		t.Errorf("heading missing")
	}
	// A post and a page both match.
	body = get(t, h, "/?s=quokka+guide").Body.String()
	if !strings.Contains(body, "Quokka Guide") {
		t.Errorf("page not found by search")
	}
	body = get(t, h, "/?s=quokka").Body.String()
	if !strings.Contains(body, "Quokka Guide") || !strings.Contains(body, "Quokka Report") {
		t.Errorf("post and page should both match")
	}
	if rec := get(t, h, "/?s=zebra"); rec.Header().Get("Link") != "" {
		t.Errorf("search must not set a canonical Link header: %q", rec.Header().Get("Link"))
	}
}

func TestFrontSearchNoMatch(t *testing.T) {
	h := newSearchServer(t, searchOpts{})
	rec := get(t, h, "/?s=nomatchwhatsoever")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "No results.") {
		t.Errorf("no match = %d, body lacks empty state", rec.Code)
	}
	for _, p := range []string{"/search/%20/", "/search/%00/"} {
		rec := get(t, h, p)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "No results.") {
			t.Errorf("GET %s = %d, want 200 with no results", p, rec.Code)
		}
	}
}

func TestFrontSearchHostile(t *testing.T) {
	h := newSearchServer(t, searchOpts{})
	terms := []string{
		"<script>alert(1)</script>", "%", "_", "' OR 1=1 --", strings.Repeat("a", 10000), "\x00", "\xff\xfe",
		"a\x00b",
	}
	for _, term := range terms {
		for _, p := range []string{"/?s=" + url.QueryEscape(term), "/search/" + url.PathEscape(term) + "/"} {
			rec := get(t, h, p)
			if rec.Code != http.StatusOK && rec.Code != http.StatusNotFound {
				t.Errorf("GET %.60s = %d, want 200 or 404", p, rec.Code)
			}
			if strings.Contains(rec.Body.String(), "<script>alert") {
				t.Errorf("GET %.60s echoes a raw script tag", p)
			}
		}
	}
	body := get(t, h, "/?s="+url.QueryEscape("<script>alert(1)</script>")).Body.String()
	if !strings.Contains(body, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Errorf("term not HTML-escaped in the page")
	}
}

func TestFrontSearchPaginationQueryForm(t *testing.T) {
	h := newSearchServer(t, searchOpts{})
	p1 := get(t, h, "/?s=quokka+report")
	if p1.Code != http.StatusOK {
		t.Fatalf("status = %d", p1.Code)
	}
	if !strings.Contains(p1.Body.String(), `href="/page/2?s=quokka&#43;report"`) {
		t.Errorf("page 1 next link wrong:\n%s", p1.Body.String())
	}
	if p1.Header().Get("Link") != "" {
		t.Errorf("Link header set")
	}
	for _, p := range []string{"/?s=quokka+report&page=2", "/page/2?s=quokka+report"} {
		rec := get(t, h, p)
		body := rec.Body.String()
		if rec.Code != http.StatusOK || !strings.Contains(body, "Quokka Report 01") || strings.Contains(body, "Quokka Report 12") {
			t.Errorf("GET %s = %d, not page 2", p, rec.Code)
		}
		if !strings.Contains(body, `href="/?s=quokka&#43;report"`) {
			t.Errorf("GET %s prev link wrong", p)
		}
	}
	if rec := get(t, h, "/?s=quokka+report&page=3"); rec.Code != http.StatusNotFound {
		t.Errorf("page past the last = %d, want 404", rec.Code)
	}
}

func TestFrontSearchTrailingSlashPageForm(t *testing.T) {
	h := newSearchServer(t, searchOpts{structure: "/%postname%/"})
	rec := get(t, h, "/page/2/?s=quokka+report")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Quokka Report 01") {
		t.Errorf("/page/2/?s= = %d", rec.Code)
	}
}

func TestFrontSearchPathForm(t *testing.T) {
	h := newSearchServer(t, searchOpts{structure: "/%postname%/"})
	p1 := get(t, h, "/search/quokka%20report/")
	if p1.Code != http.StatusOK || !strings.Contains(p1.Body.String(), "Quokka Report 12") {
		t.Fatalf("GET /search/term/ = %d", p1.Code)
	}
	if !strings.Contains(p1.Body.String(), `href="/search/quokka%20report/page/2/"`) {
		t.Errorf("path-form next link missing:\n%s", p1.Body.String())
	}
	p2 := get(t, h, "/search/quokka%20report/page/2/")
	if p2.Code != http.StatusOK || !strings.Contains(p2.Body.String(), "Quokka Report 01") {
		t.Errorf("page 2 = %d", p2.Code)
	}
	if !strings.Contains(p2.Body.String(), `href="/search/quokka%20report/"`) {
		t.Errorf("path-form prev link missing")
	}
	if rec := get(t, h, "/search/quokka%20report/page/3/"); rec.Code != http.StatusNotFound {
		t.Errorf("past the last = %d, want 404", rec.Code)
	}
	// A slash in the term: /search/a/b/ searches "a/b" and renders it.
	rec := get(t, h, "/search/zebra/solo/")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Search results for: zebra/solo") {
		t.Errorf("/search/a/b/ = %d", rec.Code)
	}
}

func TestFrontSearchEmptyAndDateQuery(t *testing.T) {
	h := newSearchServer(t, searchOpts{})
	home := get(t, h, "/").Body.String()
	for _, p := range []string{"/?s=", "/?s=%20%20"} {
		rec := get(t, h, p)
		if rec.Code != http.StatusOK || rec.Body.String() != home {
			t.Errorf("GET %s should render the home page", p)
		}
	}
	// A valid m wins over s: the March 2024 date archive, not search results.
	rec := get(t, h, "/?m=202403&s=zebra")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "Search results for") {
		t.Errorf("valid m should win over s")
	}
}

func TestFrontSearchProtected(t *testing.T) {
	anon := newSearchServer(t, searchOpts{})
	body := get(t, anon, "/?s=zanzibar").Body.String()
	if strings.Contains(body, "Locked Post") || strings.Contains(body, protectedMarker) {
		t.Errorf("anonymous search lists a protected row")
	}
	if !strings.Contains(body, "No results.") {
		t.Errorf("expected empty state for anonymous protected-only match")
	}
	fake := &fakeSessions{
		authPrincipal: auth.Principal{UserID: 1, Login: "admin", Roles: []string{auth.RoleAdministrator}, Caps: auth.CapabilitiesForRoles(auth.RoleAdministrator)},
		authSession:   domain.Session{ID: "s1", UserID: 1, CSRFToken: "tok"},
	}
	signed := newSearchServer(t, searchOpts{sessions: fake})
	rec := ppGet(signed, "/?s=zanzibar", &http.Cookie{Name: "grimoire_session", Value: "x"})
	body = rec.Body.String()
	if !strings.Contains(body, "Locked Post") {
		t.Errorf("signed-in search should list the protected row:\n%s", body)
	}
	if strings.Contains(body, protectedMarker) || strings.Contains(body, "zanzibar quokkaquux") {
		t.Errorf("a locked row must carry no body text")
	}
	if countOf(body, "Protected: ") == 0 {
		t.Errorf("locked row not marked protected")
	}
}

func TestFrontSearchNotWired(t *testing.T) {
	h := newSearchServer(t, searchOpts{noSearch: true})
	home := get(t, h, "/").Body.String()
	if rec := get(t, h, "/?s=zebra"); rec.Code != http.StatusOK || rec.Body.String() != home {
		t.Errorf("without WithFrontSearch ?s= should render the home page")
	}
	if rec := get(t, h, "/search/zebra"); rec.Code != http.StatusNotFound {
		t.Errorf("without WithFrontSearch /search/x = %d, want 404", rec.Code)
	}
}

func TestFrontSearchFallsBackToIndex(t *testing.T) {
	h := newSearchServer(t, searchOpts{dropTmpl: []string{"search.tmpl"}})
	rec := get(t, h, "/?s=zebra")
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "Zebra Solo") || strings.Contains(body, "Search results for") {
		t.Errorf("index fallback = %d:\n%s", rec.Code, body)
	}
}
