package e2e_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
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

// TestM27QueryRoutesRealDB is a READ-ONLY check of the M27 PR 2 query routes
// against a real WordPress database (task 9.2), gated like TestM27TokensRealDB.
// It runs under the site's own permalink_structure (a plain site is Flat).
//
// For the 25 newest published posts and every published page, GET /?p={id}
// (and /?page_id={id}) must answer 301 to the path the pretty permalink
// resolves to, and that path must answer 200. A ?m= string built from each
// post's post_date at hour, minute and second granularity must answer 200 with
// the matching time heading, and the second form must list the post. Password
// protected rows are redirected but their target is not read. Nothing is
// written.
func TestM27QueryRoutesRealDB(t *testing.T) {
	dsn := os.Getenv(realWPEnvDSN)
	if dsn == "" {
		t.Skipf("set %s to run the real WordPress M27 query-route check", realWPEnvDSN)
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
	rawStructure, _ := repos.Options.Get(ctx, "permalink_structure")
	rawCat, _ := repos.Options.Get(ctx, "category_base")
	rawTag, _ := repos.Options.Get(ctx, "tag_base")
	st, err := routing.Parse(rawStructure, rawCat, rawTag)
	if err != nil {
		t.Skipf("permalink_structure %q is not supported (%v)", rawStructure, err)
	}
	enricher := content.NewPostPathEnricher(repos.PostTerms, repos.TermReader, repos.Users, options)
	eng, err := render.Load(filepath.Join("..", "..", "themes"), "default")
	if err != nil {
		t.Fatalf("render.Load: %v", err)
	}
	pages := content.NewPageService(repos.PageReader, repos.Posts)
	srv := web.NewServer(
		content.NewPostService(repos.Posts).WithCounter(repos.PostCounter).WithAuthors(repos.Users),
		content.NewTermService(repos.Terms, repos.Posts).WithHierarchy(repos.TermReader),
		options, eng, nil,
	).WithPermalinks(st).WithPostPaths(enricher).WithPages(pages)
	ts := httptest.NewServer(srv.Routes())
	t.Cleanup(ts.Close)
	stop := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	posts, err := repos.Posts.RecentPosts(ctx, 25, 0)
	if err != nil {
		t.Fatalf("RecentPosts: %v (a MySQL DSN needs parseTime=true)", err)
	}
	if len(posts) == 0 {
		t.Skip("no published posts in the target database")
	}
	var redirected, served, timeForms int
	for _, p := range posts {
		if p.Type != "post" {
			continue
		}
		want := p
		if st.Wide() {
			if err := enricher.Enrich(ctx, st, &want); err != nil {
				t.Fatalf("Enrich(post %d): %v", p.ID, err)
			}
		}
		path := st.Canonical(want)
		for _, q := range []string{"/?p=", "/?page_id="} {
			resp, body := realWPGet(t, stop, ts.URL+q+strconv.FormatInt(p.ID, 10))
			if resp.StatusCode != http.StatusMovedPermanently || resp.Header.Get("Location") != path {
				t.Errorf("GET %s%d = %d Location %q, want 301 %q (body %.100s)", q, p.ID, resp.StatusCode, resp.Header.Get("Location"), path, body)
				continue
			}
			redirected++
		}
		if p.Password == "" && realWPPathSafeSlug(p.Slug) {
			if resp, body := realWPGet(t, stop, ts.URL+path); resp.StatusCode != http.StatusOK {
				t.Errorf("GET %s = %d, want 200 (Location %q, body %.100s)", path, resp.StatusCode, resp.Header.Get("Location"), body)
			} else {
				served++
			}
		}
		d := p.Date
		for _, f := range []struct{ m, heading string }{
			{d.Format("2006010215"), d.Format("2 January 2006, 15:00")},
			{d.Format("200601021504"), d.Format("2 January 2006, 15:04")},
			{d.Format("20060102150405"), d.Format("2 January 2006, 15:04:05")},
		} {
			resp, body := realWPGet(t, stop, ts.URL+"/?m="+f.m)
			if resp.StatusCode != http.StatusOK || !strings.Contains(body, f.heading) {
				t.Errorf("post %d: GET /?m=%s = %d, want 200 with the heading %q", p.ID, f.m, resp.StatusCode, f.heading)
				continue
			}
			// The default theme's list cards link the post by its slug, which then
			// redirects to the canonical path (existing behavior), so the slug
			// link is what marks the post as listed.
			if len(f.m) == 14 && realWPPathSafeSlug(p.Slug) && !strings.Contains(body, `href="/`+p.Slug) {
				t.Errorf("post %d: GET /?m=%s does not list the post (slug %s)", p.ID, f.m, p.Slug)
			}
			timeForms++
		}
	}
	// Every published page: ?page_id= lands on a path that answers 200.
	var pageCount, pagesServed int
	var after int64
	for {
		nodes, err := repos.PageReader.ListPages(ctx, after, 500)
		if err != nil {
			t.Fatalf("ListPages: %v", err)
		}
		for _, n := range nodes {
			after = n.ID
			if n.Status != "publish" {
				continue
			}
			pageCount++
			resp, body := realWPGet(t, stop, ts.URL+"/?page_id="+strconv.FormatInt(n.ID, 10))
			if resp.StatusCode != http.StatusMovedPermanently {
				t.Errorf("GET /?page_id=%d = %d, want 301 (body %.100s)", n.ID, resp.StatusCode, body)
				continue
			}
			loc := resp.Header.Get("Location")
			if r2, b2 := realWPGet(t, stop, ts.URL+loc); r2.StatusCode != http.StatusOK {
				t.Errorf("GET %s (from ?page_id=%d) = %d, want 200 (body %.100s)", loc, n.ID, r2.StatusCode, b2)
			} else {
				pagesServed++
			}
		}
		if len(nodes) < 500 {
			break
		}
	}
	t.Logf("structure %q: posts checked=%d, ?p=/?page_id= redirects verified=%d, canonical targets served 200=%d, ?m= time forms verified=%d, published pages=%d (served %d)",
		rawStructure, len(posts), redirected, served, timeForms, pageCount, pagesServed)
}
