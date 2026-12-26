package e2e_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	"github.com/roboweaver/grimoire/internal/config"
	"github.com/roboweaver/grimoire/internal/content"
	"github.com/roboweaver/grimoire/internal/render"
	"github.com/roboweaver/grimoire/internal/routing"
	"github.com/roboweaver/grimoire/internal/storage"
	"github.com/roboweaver/grimoire/internal/web"
)

// m27HTTPCap bounds the posts driven over HTTP per structure.
const m27HTTPCap = 200

// TestM27TokensRealDB is a READ-ONLY census of the M27 PR 1 permalink tokens
// (%category%, %author%, %hour%, %minute%, %second%) against a real WordPress
// database (task 4.2). It uses GRIMOIRE_TEST_WP_DSN and
// GRIMOIRE_TEST_WP_PREFIX and skips without the DSN.
//
// For every published post and each of three structures it builds Canonical
// through PostPathEnricher and classifies the path back to the same post. For a
// bounded sample it resolves the path through the handler on the real
// repositories and requires 200 with no redirect. Password-protected rows are
// not requested (they stay gated). For every post with several categories it
// checks the primary category against a direct MIN(term_id) query. Nothing is
// written.
func TestM27TokensRealDB(t *testing.T) {
	dsn := os.Getenv(realWPEnvDSN)
	if dsn == "" {
		t.Skipf("set %s to run the real WordPress M27 token check", realWPEnvDSN)
	}
	prefix := os.Getenv(realWPEnvPrefix)
	if prefix == "" {
		prefix = realWPDefaultPrefix
	}
	if !regexp.MustCompile(`^[A-Za-z0-9_]+$`).MatchString(prefix) {
		t.Fatalf("%s=%q is not a plain table prefix", realWPEnvPrefix, prefix)
	}
	ctx := t.Context()
	repos, err := storage.New(config.DatabaseConfig{Vendor: "mysql", DSN: dsn, TablePrefix: prefix})
	if err != nil {
		t.Fatalf("storage.New: %v", err)
	}
	t.Cleanup(func() { _ = repos.Close() })
	options := content.NewOptionService(repos.Options)
	enricher := content.NewPostPathEnricher(repos.PostTerms, repos.TermReader, repos.Users, options)
	posts, err := repos.Posts.RecentPosts(ctx, 5000, 0)
	if err != nil {
		t.Fatalf("RecentPosts: %v (a MySQL DSN needs parseTime=true)", err)
	}
	if len(posts) == 0 {
		t.Skip("no published posts in the target database")
	}
	eng, err := render.Load(filepath.Join("..", "..", "themes"), "default")
	if err != nil {
		t.Fatalf("render.Load: %v", err)
	}
	stop := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	structures := []string{
		"/%category%/%postname%/",
		"/%author%/%postname%/",
		"/%year%/%monthnum%/%day%/%hour%/%minute%/%second%/%postname%/",
	}
	for _, raw := range structures {
		st, err := routing.Parse(raw, "", "")
		if err != nil {
			t.Fatalf("routing.Parse(%q): %v", raw, err)
		}
		srv := web.NewServer(
			content.NewPostService(repos.Posts).WithCounter(repos.PostCounter).WithAuthors(repos.Users),
			content.NewTermService(repos.Terms, repos.Posts).WithHierarchy(repos.TermReader),
			options, eng, nil,
		).WithPermalinks(st).WithPostPaths(enricher)
		ts := httptest.NewServer(srv.Routes())
		var built, empty, protected, requested, skippedSlug int
		for _, p := range posts {
			if p.Type != "post" {
				continue
			}
			if err := enricher.Enrich(ctx, st, &p); err != nil {
				t.Fatalf("%s: Enrich(post %d): %v", raw, p.ID, err)
			}
			path := st.Canonical(p)
			built++
			if st.UsesCategory() && len(p.CategoryAncestry) == 0 {
				empty++
			}
			back := st.Classify(path)
			if back.Kind != routing.KindPost {
				t.Errorf("%s: post %d path %q classified as kind %v, want KindPost", raw, p.ID, path, back.Kind)
				continue
			}
			if p.Password != "" {
				protected++
				continue
			}
			if requested >= m27HTTPCap || !realWPPathSafeSlug(p.Slug) {
				if !realWPPathSafeSlug(p.Slug) {
					skippedSlug++
				}
				continue
			}
			requested++
			resp, body := realWPGet(t, stop, ts.URL+path)
			if resp.StatusCode != http.StatusOK {
				t.Errorf("%s: GET %s = %d, want 200 (Location %q, body %.120s)",
					raw, path, resp.StatusCode, resp.Header.Get("Location"), body)
			}
		}
		ts.Close()
		t.Logf("%s: posts=%d canonical built=%d no category segment=%d protected not requested=%d requested over HTTP=%d unsafe slug skipped=%d",
			raw, len(posts), built, empty, protected, requested, skippedSlug)
	}

	// Lowest term_id rule against a direct query, for posts with several categories.
	catSt, err := routing.Parse("/%category%/%postname%/", "", "")
	if err != nil {
		t.Fatalf("routing.Parse: %v", err)
	}
	rows, err := repos.DB().QueryContext(ctx, fmt.Sprintf(
		"SELECT tr.object_id, MIN(tt.term_id), COUNT(*) FROM `%[1]sterm_relationships` tr "+
			"JOIN `%[1]sterm_taxonomy` tt ON tt.term_taxonomy_id = tr.term_taxonomy_id AND tt.taxonomy = 'category' "+
			"GROUP BY tr.object_id HAVING COUNT(*) > 1", prefix))
	if err != nil {
		t.Fatalf("multi-category query: %v", err)
	}
	type multi struct{ post, minTerm int64 }
	var ms []multi
	for rows.Next() {
		var m multi
		var n int
		if err := rows.Scan(&m.post, &m.minTerm, &n); err != nil {
			_ = rows.Close()
			t.Fatalf("scan: %v", err)
		}
		ms = append(ms, m)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		t.Fatalf("multi-category query: %v", err)
	}
	_ = rows.Close()
	hier, err := content.LoadTermHierarchy(ctx, repos.TermReader, content.TaxonomyCategory)
	if err != nil {
		t.Fatalf("LoadTermHierarchy: %v", err)
	}
	checked := 0
	for _, m := range ms {
		p, err := repos.Posts.PublishedByID(ctx, m.post, "post")
		if err != nil {
			continue // not a readable post row (for example an attachment)
		}
		if err := enricher.Enrich(ctx, catSt, &p); err != nil {
			t.Fatalf("Enrich(post %d): %v", p.ID, err)
		}
		want := hier.Ancestry(m.minTerm)
		if !slices.Equal(p.CategoryAncestry, want) {
			t.Errorf("post %d: ancestry %v, want %v (lowest term_id %d)", p.ID, p.CategoryAncestry, want, m.minTerm)
		}
		checked++
	}
	t.Logf("posts with several categories=%d checked against MIN(term_id)=%d", len(ms), checked)
}
