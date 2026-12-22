package e2e_test

import (
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/roboweaver/grimoire/internal/config"
	"github.com/roboweaver/grimoire/internal/content"
	"github.com/roboweaver/grimoire/internal/storage"
)

// TestM26RealDBE2E is a READ-ONLY census of the front page, sticky and page
// template data in a real WordPress database (M26 task 10.2). It uses the same
// GRIMOIRE_TEST_WP_DSN and GRIMOIRE_TEST_WP_PREFIX as the other real-database
// checks and skips without the DSN.
//
// It reads show_on_front, page_on_front, page_for_posts and sticky_posts
// through OptionService, parses them with FrontPage and StickyIDs, runs
// RecentPageSticky for pages 1 and 2, and reads PageTemplate for every page. A
// read error fails; any stored value (default, empty, a:0:{}, ids of trashed or
// missing rows) must be handled without error or panic. Nothing is written.
func TestM26RealDBE2E(t *testing.T) {
	dsn := os.Getenv(realWPEnvDSN)
	if dsn == "" {
		t.Skipf("set %s to run the real WordPress M26 check", realWPEnvDSN)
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
	t.Cleanup(func() { repos.Close() })

	opts := content.NewOptionService(repos.Options)
	front := opts.FrontPage(ctx)
	rawSticky, err := opts.GetErr(ctx, content.OptionStickyPosts)
	if err != nil {
		t.Fatalf("read sticky_posts: %v", err)
	}
	sticky := content.StickyIDs(rawSticky)
	t.Logf("show_on_front static=%v page_on_front=%d page_for_posts=%d sticky ids=%d (raw %d bytes)",
		front.Static, front.FrontID, front.PostsPageID, len(sticky), len(rawSticky))

	posts := content.NewPostService(repos.Posts).WithCounter(repos.PostCounter)
	for page := 1; page <= 2; page++ {
		rows, pg, err := posts.RecentPageSticky(ctx, page, content.DefaultPerPage, sticky)
		if err != nil {
			t.Fatalf("RecentPageSticky page %d: %v", page, err)
		}
		seen := map[int64]bool{}
		for _, p := range rows {
			if seen[p.ID] {
				t.Errorf("page %d lists post %d twice", page, p.ID)
			}
			seen[p.ID] = true
		}
		t.Logf("page %d: rows=%d total pages=%d", page, len(rows), pg.TotalPages)
	}

	pageRows, err := repos.DB().QueryContext(ctx,
		"SELECT ID FROM `"+prefix+"posts` WHERE post_type = 'page' ORDER BY ID")
	if err != nil {
		t.Fatalf("list pages: %v", err)
	}
	var ids []int64
	for pageRows.Next() {
		var id int64
		if err := pageRows.Scan(&id); err != nil {
			pageRows.Close()
			t.Fatalf("scan: %v", err)
		}
		ids = append(ids, id)
	}
	if err := pageRows.Err(); err != nil {
		pageRows.Close()
		t.Fatalf("list pages: %v", err)
	}
	pageRows.Close()

	perValue := map[string]int{}
	for _, id := range ids {
		v, err := repos.PageTemplate.PageTemplate(ctx, id)
		if err != nil {
			t.Fatalf("PageTemplate(%d): %v", id, err)
		}
		perValue[v]++
	}
	// An id that does not exist reads as no template, not an error.
	if v, err := repos.PageTemplate.PageTemplate(ctx, 1<<40); err != nil || v != "" {
		t.Errorf("PageTemplate(missing) = %q, %v; want \"\", nil", v, err)
	}
	t.Logf("pages=%d page template values=%v", len(ids), perValue)
}

// TestM26RealDBSearchE2E runs the front-end search service over a real
// WordPress database (M26 task 14.1). For the three most frequent title words
// of the published rows it reads pages 1 and 2, anonymous and signed in, and
// requires no error and no row with a post_password in an anonymous result.
// Nothing is written. It skips without GRIMOIRE_TEST_WP_DSN.
func TestM26RealDBSearchE2E(t *testing.T) {
	dsn := os.Getenv(realWPEnvDSN)
	if dsn == "" {
		t.Skipf("set %s to run the real WordPress M26 search check", realWPEnvDSN)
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

	rows, err := repos.DB().QueryContext(ctx,
		"SELECT post_title FROM `"+prefix+"posts` WHERE post_status = 'publish' AND post_type IN ('post', 'page')")
	if err != nil {
		t.Fatalf("list titles: %v", err)
	}
	freq := map[string]int{}
	for rows.Next() {
		var title string
		if err := rows.Scan(&title); err != nil {
			_ = rows.Close()
			t.Fatalf("scan: %v", err)
		}
		for _, w := range strings.Fields(strings.ToLower(title)) {
			if w = strings.Trim(w, `.,:;!?"'()[]`); len(w) >= 4 {
				freq[w]++
			}
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		t.Fatalf("list titles: %v", err)
	}
	_ = rows.Close()
	words := make([]string, 0, len(freq))
	for w := range freq {
		words = append(words, w)
	}
	sort.Slice(words, func(i, j int) bool {
		if freq[words[i]] != freq[words[j]] {
			return freq[words[i]] > freq[words[j]]
		}
		return words[i] < words[j]
	})
	if len(words) > 3 {
		words = words[:3]
	}
	if len(words) == 0 {
		t.Skip("no title words to search for")
	}

	svc := content.NewSearchService(repos.PostSearch, repos.TermReader, nil)
	for _, w := range words {
		for page := 1; page <= 2; page++ {
			anon, anonPg, err := svc.SearchPage(ctx, content.PostSearchInput{Search: w}, page, content.DefaultPerPage)
			if err != nil {
				t.Fatalf("SearchPage(%q, page %d, anonymous): %v", w, page, err)
			}
			for _, p := range anon {
				if p.Password != "" {
					t.Errorf("anonymous search %q page %d returned protected row %d", w, page, p.ID)
				}
			}
			signed, signedPg, err := svc.SearchPage(ctx, content.PostSearchInput{Search: w, Authenticated: true}, page, content.DefaultPerPage)
			if err != nil {
				t.Fatalf("SearchPage(%q, page %d, signed in): %v", w, page, err)
			}
			t.Logf("search %q page %d: anonymous rows=%d total=%d, signed in rows=%d total=%d",
				w, page, len(anon), anonPg.Total, len(signed), signedPg.Total)
		}
	}
}
