package e2e_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/roboweaver/grimoire/internal/config"
	"github.com/roboweaver/grimoire/internal/content"
	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/roboweaver/grimoire/internal/storage"
)

// realWPEnvURL is the optional base URL of the WordPress site behind the
// database, for comparing the ordered ids of a search with WordPress's own.
const realWPEnvURL = "GRIMOIRE_TEST_WP_URL"

// TestM24SearchRealDB is a READ-ONLY check of SearchService.SearchPosts against
// a real WordPress database (M24 task 15.2). It uses GRIMOIRE_TEST_WP_DSN and
// GRIMOIRE_TEST_WP_PREFIX like the other real-database checks and skips
// without the DSN.
//
// It picks one common word, one rare word, one two-word phrase and an
// exclusion from the real titles, then requires each search to succeed, to
// return only publish rows, to return no protected row when the caller is
// anonymous, and to report a total equal to a direct SELECT COUNT(*) with the
// equivalent WHERE. It logs the elapsed time of each query. With
// GRIMOIRE_TEST_WP_URL also set it fetches the same searches from the
// WordPress REST route and logs whether the ordered ids agree; that comparison
// is logged, never failed, because WordPress plugins can change search.
//
// Nothing is written. Only SELECT statements run.
func TestM24SearchRealDB(t *testing.T) {
	dsn := os.Getenv(realWPEnvDSN)
	if dsn == "" {
		t.Skipf("set %s to run the real WordPress search check", realWPEnvDSN)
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
	db := repos.DB()
	svc := content.NewSearchService(repos.PostSearch, repos.TermReader, nil)

	// Words come from the titles of published posts and pages.
	rows, err := db.QueryContext(ctx,
		"SELECT post_title FROM `"+prefix+"posts` WHERE post_status = 'publish' AND post_type IN ('post','page') AND post_password = '' ORDER BY ID LIMIT 5000")
	if err != nil {
		t.Fatalf("read titles: %v", err)
	}
	wordRE := regexp.MustCompile(`^[A-Za-z0-9]{4,}$`)
	freq := map[string]int{}
	var phrase string
	for rows.Next() {
		var title string
		if err := rows.Scan(&title); err != nil {
			rows.Close()
			t.Fatalf("scan: %v", err)
		}
		fields := strings.Fields(title)
		seen := map[string]bool{}
		for _, f := range fields {
			w := strings.ToLower(f)
			if wordRE.MatchString(w) && !seen[w] {
				seen[w] = true
				freq[w]++
			}
		}
		if phrase == "" && len(fields) >= 2 && wordRE.MatchString(fields[0]) && wordRE.MatchString(fields[1]) {
			phrase = fields[0] + " " + fields[1]
		}
	}
	rows.Close()
	if len(freq) == 0 {
		t.Skip("no published titles with a usable word")
	}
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
	common, rare := words[0], words[len(words)-1]
	queries := []string{common, rare}
	if phrase != "" {
		queries = append(queries, `"`+phrase+`"`)
	}
	if common != rare {
		queries = append(queries, common+" -"+rare)
	}

	types := []string{"post", "page"}
	for _, q := range queries {
		for _, authed := range []bool{false, true} {
			name := fmt.Sprintf("%s authed=%v", q, authed)
			start := time.Now()
			got, total, err := svc.SearchPosts(ctx, content.PostSearchInput{Search: q, Authenticated: authed, Limit: 100})
			elapsed := time.Since(start)
			if err != nil {
				t.Fatalf("%s: SearchPosts: %v", name, err)
			}
			t.Logf("%-40s total=%d returned=%d elapsed=%s", name, total, len(got), elapsed)

			for _, p := range got {
				if p.Status != "publish" {
					t.Errorf("%s: row %d has status %q", name, p.ID, p.Status)
				}
				if !authed {
					var pw string
					if err := db.QueryRowContext(ctx, "SELECT post_password FROM `"+prefix+"posts` WHERE ID = ?", p.ID).Scan(&pw); err != nil {
						t.Fatalf("%s: read password of %d: %v", name, p.ID, err)
					}
					if pw != "" {
						t.Errorf("%s: anonymous search returned protected row %d", name, p.ID)
					}
				}
			}

			terms, _ := content.ParseSearchTerms(q)
			where := []string{"post_status = 'publish'", "post_type IN ('" + strings.Join(types, "','") + "')"}
			var args []any
			if !authed {
				where = append(where, "post_password = ''")
			}
			for _, tm := range terms {
				pat := "%" + strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(strings.ToLower(tm.Text)) + "%"
				op, join := "LIKE", " OR "
				if tm.Exclude {
					op, join = "NOT LIKE", " AND "
				}
				where = append(where, "(LOWER(post_title) "+op+" ? ESCAPE '!'"+join+
					"LOWER(post_excerpt) "+op+" ? ESCAPE '!'"+join+"LOWER(post_content) "+op+" ? ESCAPE '!')")
				args = append(args, pat, pat, pat)
			}
			var want int
			if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM `"+prefix+"posts` WHERE "+strings.Join(where, " AND "), args...).Scan(&want); err != nil {
				t.Fatalf("%s: direct count: %v", name, err)
			}
			if total != want {
				t.Errorf("%s: total = %d, direct COUNT(*) = %d", name, total, want)
			}
			if !authed {
				compareWithWordPress(t, q, got)
			}
		}
	}
}

// compareWithWordPress logs whether the ordered ids of got match the ids the
// WordPress REST route returns for the same search. It never fails the test.
func compareWithWordPress(t *testing.T, q string, got []domain.Post) {
	t.Helper()
	base := os.Getenv(realWPEnvURL)
	if base == "" {
		return
	}
	client := &http.Client{Timeout: 20 * time.Second}
	u := strings.TrimRight(base, "/") + "/wp-json/wp/v2/search?per_page=100&search=" + url.QueryEscape(q)
	resp, err := client.Get(u)
	if err != nil {
		t.Logf("WordPress search %q: request failed: %v", q, err)
		return
	}
	defer resp.Body.Close()
	var hits []struct {
		ID int64 `json:"id"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&hits) != nil {
		t.Logf("WordPress search %q: status %d, body not a result list", q, resp.StatusCode)
		return
	}
	agree := len(hits) == len(got)
	for i := 0; agree && i < len(hits); i++ {
		agree = hits[i].ID == got[i].ID
	}
	t.Logf("WordPress search %q: ordered ids agree = %v (WordPress %d rows, grimoire %d rows)", q, agree, len(hits), len(got))
}
