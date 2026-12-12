package web_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
	"github.com/roboweaver/grimoire/internal/storage/rebind"
	"github.com/roboweaver/grimoire/internal/storage/storagetest"
	"github.com/roboweaver/grimoire/internal/web"
)

// fakePageTemplates is a domain.PageTemplateReader over a fixed map.
type fakePageTemplates map[int64]string

func (f fakePageTemplates) PageTemplate(_ context.Context, id int64) (string, error) {
	return f[id], nil
}

// hierOpts configures newHierarchyServer.
type hierOpts struct {
	// files are extra templates (path under templates/ -> body) added to a copy
	// of themes/default. Pass a marker() body to learn which file won.
	files map[string]string
	// pageTemplates is wired through WithPageTemplates when non-nil.
	pageTemplates domain.PageTemplateReader
	// full wires the admin SPA, the REST API, uploads and the custom registry
	// (post type "product", taxonomy "genre") so every mounted sub-router exists.
	full bool
	// seed runs after storagetest.SeedFixtures.
	seed seedFunc
	// pages wires the nested page service (WithPages).
	pages bool
	// drop lists template files (path under templates/) removed from the copy,
	// so a test can model a theme that lacks one the default theme ships.
	drop []string
	// noThemeCopy loads the repository's default theme as it is.
	noThemeCopy bool
}

// marker is a content template whose body names the file that rendered.
func marker(name string) string {
	return `{{define "content"}}MARKER:` + name + `{{end}}`
}

// newHierarchyServer builds a server over a temp copy of the default theme with
// opts.files layered on, so a test can place marker templates.
func newHierarchyServer(t *testing.T, opts hierOpts) http.Handler {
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
	if opts.seed != nil {
		if err := opts.seed(ctx, repos.DB(), cfg.Vendor, cfg.TablePrefix); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}

	themes := filepath.Join("..", "..", "themes")
	if !opts.noThemeCopy {
		themes = t.TempDir()
		if err := os.CopyFS(filepath.Join(themes, "default"), os.DirFS(filepath.Join("..", "..", "themes", "default"))); err != nil {
			t.Fatalf("copy theme: %v", err)
		}
		for _, name := range opts.drop {
			if err := os.Remove(filepath.Join(themes, "default", "templates", name)); err != nil {
				t.Fatal(err)
			}
		}
		for name, body := range opts.files {
			p := filepath.Join(themes, "default", "templates", name)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	eng, err := render.Load(themes, "default")
	if err != nil {
		t.Fatalf("render.Load: %v", err)
	}
	st, err := routing.Parse("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	posts := content.NewPostService(repos.Posts).WithCounter(repos.PostCounter).WithAuthors(repos.Users)
	terms := content.NewTermService(repos.Terms, repos.Posts).WithHierarchy(repos.TermReader)
	srv := web.NewServer(posts, terms, content.NewOptionService(repos.Options), eng, nil)
	if opts.full {
		yes := true
		reg, err := registry.Build(config.ContentConfig{
			PostTypes: []config.PostTypeConfig{{Name: "product", Public: &yes, Slug: "product", WithFront: &yes,
				HasArchive: config.HasArchive{Enabled: true, Slug: "products"}, Taxonomies: []string{"genre"}}},
			Taxonomies: []config.TaxonomyConfig{{Name: "genre", Public: &yes, Slug: "genre", WithFront: &yes, ObjectTypes: []string{"product"}}},
		}, st)
		if err != nil {
			t.Fatalf("registry.Build: %v", err)
		}
		types, taxes := reg.Routes()
		st = st.WithCustomTypes(types, taxes)
		mapper := content.NewRESTMapper(repos.PostTerms, repos.PostMeta, repos.UserMeta, "wp_").WithPermalinks(st).WithRegistry(reg)
		adminSvc := content.NewAdminService(repos.AdminPosts, repos.PostWriter, repos.PostCounter, repos.UserCounter, repos.TermCounter, repos.Users)
		srv = srv.WithPermalinks(st).
			WithThemeStatic(filepath.Join("..", "..", "themes"), "default").
			WithAuth(&fakeSessions{authErr: auth.ErrInvalidCredentials}, web.AuthConfig{}).
			WithAdmin(admin.Handler("/admin"), adminSvc).
			WithREST(mapper, repos.AdminPosts, repos.PostWriter, repos.Posts, repos.Media, repos.Users, 0).
			WithRegistry(reg, content.NewCustomPostService(repos.PostNodeReader, repos.Posts))
	} else {
		srv = srv.WithThemeStatic(filepath.Join("..", "..", "themes"), "default").WithPermalinks(st)
	}
	if opts.pages {
		srv = srv.WithPages(content.NewPageService(repos.PageReader, repos.Posts))
	}
	if opts.pageTemplates != nil {
		srv = srv.WithPageTemplates(opts.pageTemplates)
	}
	return srv.Routes()
}

// seedProduct inserts a published "product" row with the given slug and id,
// filed under the "genre" term noir (taxonomy id 70).
func seedProduct(ctx context.Context, db *sql.DB, vendor, prefix string) error {
	q := `INSERT INTO ` + prefix + `posts (` + rebind.Ident(vendor, "ID") +
		`, post_author, post_date, post_content, post_title, post_excerpt, post_status, post_name, post_type, comment_status) ` +
		`VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	if _, err := db.ExecContext(ctx, rebind.Rebind(vendor, q), 501, 1, "2024-03-01 00:00:00",
		"<p>widget body</p>", "Widget", "", "publish", "widget", "product", "closed"); err != nil {
		return err
	}
	for _, s := range []string{
		`INSERT INTO ` + prefix + `terms (term_id, name, slug) VALUES (60, 'Noir', 'noir')`,
		`INSERT INTO ` + prefix + `term_taxonomy (term_taxonomy_id, term_id, taxonomy, description, parent, count) VALUES (70, 60, 'genre', '', 0, 1)`,
		`INSERT INTO ` + prefix + `term_relationships (object_id, term_taxonomy_id, term_order) VALUES (501, 70, 0)`,
	} {
		if _, err := db.ExecContext(ctx, s); err != nil {
			return err
		}
	}
	return nil
}

func hget(h http.Handler, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

// wantMarker asserts GET path answers 200 with the named marker template.
func wantMarker(t *testing.T, h http.Handler, path, name string) {
	t.Helper()
	rec := hget(h, path)
	if got := markerTail(rec.Body.String()); rec.Code != http.StatusOK || got != "MARKER:"+name {
		t.Fatalf("GET %s = %d, marker %q, want %q; body: %.300s", path, rec.Code, got, "MARKER:"+name, rec.Body.String())
	}
}

// markerTail returns the body from the first MARKER on, so a name that is a
// prefix of another (page vs page-about) is not mistaken for it.
func markerTail(body string) string {
	i := strings.Index(body, "MARKER:")
	if i < 0 {
		return ""
	}
	rest := body[i:]
	if j := strings.IndexAny(rest, "<\n\r"); j >= 0 {
		return rest[:j]
	}
	return rest
}

func TestCandidatesSingularHandlers(t *testing.T) {
	all := map[string]string{
		"page-about.tmpl":          marker("page-about"),
		"page-5.tmpl":              marker("page-5"),
		"single-post-hello-1.tmpl": marker("single-post-hello-1"),
		"single-post.tmpl":         marker("single-post"),
		"single.tmpl":              marker("single"),
		"wide.tmpl":                marker("wide"),
	}
	without := func(names ...string) map[string]string {
		m := map[string]string{}
		for k, v := range all {
			m[k] = v
		}
		for _, n := range names {
			delete(m, n+".tmpl")
		}
		return m
	}
	t.Run("page slug beats page id", func(t *testing.T) {
		wantMarker(t, newHierarchyServer(t, hierOpts{files: all}), "/about", "page-about")
	})
	t.Run("page id when no slug file", func(t *testing.T) {
		wantMarker(t, newHierarchyServer(t, hierOpts{files: without("page-about")}), "/about", "page-5")
	})
	t.Run("post slug beats type beats single", func(t *testing.T) {
		wantMarker(t, newHierarchyServer(t, hierOpts{files: all}), "/hello-1", "single-post-hello-1")
		wantMarker(t, newHierarchyServer(t, hierOpts{files: without("single-post-hello-1")}), "/hello-1", "single-post")
		wantMarker(t, newHierarchyServer(t, hierOpts{files: without("single-post-hello-1", "single-post")}), "/hello-1", "single")
	})
	t.Run("custom type", func(t *testing.T) {
		files := map[string]string{"single-product.tmpl": marker("single-product"), "single.tmpl": marker("single")}
		wantMarker(t, newHierarchyServer(t, hierOpts{files: files, full: true, seed: seedProduct}), "/product/widget", "single-product")
	})
	t.Run("template value selects wide on a page and a post", func(t *testing.T) {
		tpl := fakePageTemplates{5: "templates/wide.php", 1: "templates/wide.php"}
		h := newHierarchyServer(t, hierOpts{files: all, pageTemplates: tpl})
		wantMarker(t, h, "/about", "wide")
		wantMarker(t, h, "/hello-1", "wide")
	})
	t.Run("default and unknown template values are ignored", func(t *testing.T) {
		tpl := fakePageTemplates{5: "default", 1: "templates/nowhere.php"}
		h := newHierarchyServer(t, hierOpts{files: all, pageTemplates: tpl})
		wantMarker(t, h, "/about", "page-about")
		wantMarker(t, h, "/hello-1", "single-post-hello-1")
	})
}

func TestCandidatesArchiveHandlers(t *testing.T) {
	all := map[string]string{
		"category-news.tmpl":       marker("category-news"),
		"category-10.tmpl":         marker("category-10"),
		"tag-golang.tmpl":          marker("tag-golang"),
		"author-admin.tmpl":        marker("author-admin"),
		"author-1.tmpl":            marker("author-1"),
		"archive-product.tmpl":     marker("archive-product"),
		"taxonomy-genre-noir.tmpl": marker("taxonomy-genre-noir"),
		"taxonomy-genre.tmpl":      marker("taxonomy-genre"),
		"taxonomy.tmpl":            marker("taxonomy"),
		"archive.tmpl":             marker("archive"),
	}
	without := func(names ...string) map[string]string {
		m := map[string]string{}
		for k, v := range all {
			m[k] = v
		}
		for _, n := range names {
			delete(m, n+".tmpl")
		}
		return m
	}
	h := newHierarchyServer(t, hierOpts{files: all, full: true, seed: seedProduct})
	wantMarker(t, h, "/category/news", "category-news")
	wantMarker(t, h, "/tag/golang", "tag-golang")
	wantMarker(t, h, "/author/admin", "author-admin")
	wantMarker(t, h, "/products", "archive-product")
	wantMarker(t, h, "/genre/noir", "taxonomy-genre-noir")

	h = newHierarchyServer(t, hierOpts{files: without("category-news", "author-admin", "taxonomy-genre-noir", "archive-product"), full: true, seed: seedProduct})
	wantMarker(t, h, "/category/news", "category-10")
	wantMarker(t, h, "/author/admin", "author-1")
	wantMarker(t, h, "/genre/noir", "taxonomy-genre")
	wantMarker(t, h, "/products", "archive")
	h = newHierarchyServer(t, hierOpts{files: without("category-news", "author-admin", "taxonomy-genre-noir", "taxonomy-genre", "archive-product"), full: true, seed: seedProduct})
	wantMarker(t, h, "/genre/noir", "taxonomy")
}

// TestCandidatesNoNewFilesKeepsGoldenBodies pins that a theme with none of the
// new template files renders the same bodies as the unmodified default theme.
func TestCandidatesNoNewFilesKeepsGoldenBodies(t *testing.T) {
	copied := newHierarchyServer(t, hierOpts{pageTemplates: fakePageTemplates{5: "templates/wide.php"}})
	plain := newHierarchyServer(t, hierOpts{noThemeCopy: true})
	for _, path := range []string{"/", "/hello-1", "/about", "/category/news", "/tag/golang", "/author/admin"} {
		a, b := hget(copied, path), hget(plain, path)
		if a.Code != b.Code || a.Body.String() != b.Body.String() {
			t.Errorf("GET %s differs: %d vs %d", path, a.Code, b.Code)
		}
	}
}

// TestCandidatesProtectedStaysLocked pins that a candidate template reached for
// a protected post is still handed the locked view: no body, no leak marker.
func TestCandidatesProtectedStaysLocked(t *testing.T) {
	files := map[string]string{
		"single-post-" + protectedSlug + ".tmpl": `{{define "content"}}BODY[{{.Post.Content}}]LOCKED[{{.Post.Locked}}]{{end}}`,
		"category-news.tmpl":                     `{{define "content"}}{{range .Posts}}[{{.Content}}|{{.Excerpt}}]{{end}}{{end}}`,
	}
	h := newHierarchyServer(t, hierOpts{files: files, seed: seedProtectedPost})
	rec := hget(h, "/"+protectedSlug)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "BODY[]LOCKED[true]") {
		t.Fatalf("protected single: %d %.300s", rec.Code, rec.Body.String())
	}
	for _, path := range []string{"/" + protectedSlug, "/category/news"} {
		body := hget(h, path).Body.String()
		if strings.Contains(body, protectedMarker) || strings.Contains(body, "zanzibar") {
			t.Fatalf("GET %s leaked the protected body: %.300s", path, body)
		}
	}
}
