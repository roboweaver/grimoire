package web_test

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"testing"

	"github.com/roboweaver/grimoire/internal/storage/rebind"
)

const stickyHome = `{{define "content"}}MARKER:home|{{range .Posts}}[{{.Title}}]{{end}}{{end}}`

// seedStickyTerms files two of the 12 seeded posts under the news category.
func seedStickyTerms(ctx context.Context, db *sql.DB, vendor, prefix string) error {
	for _, id := range []int{705, 701} {
		if _, err := db.ExecContext(ctx, rebind.Rebind(vendor,
			`INSERT INTO `+prefix+`term_relationships (object_id, term_taxonomy_id, term_order) VALUES (?, ?, ?)`), id, 20, 0); err != nil {
			return err
		}
	}
	return nil
}

func stickyServer(t *testing.T, sticky string, extra ...seedFunc) http.Handler {
	t.Helper()
	seeds := []seedFunc{seedManyPosts(12), seedStickyTerms}
	if sticky != "" {
		seeds = append(seeds, seedOptions(map[string]string{"sticky_posts": sticky}))
	}
	seeds = append(seeds, extra...)
	return newHierarchyServer(t, hierOpts{files: map[string]string{"home.tmpl": stickyHome}, seed: seedAll(seeds...)})
}

func titlesOf(body string) string {
	i := strings.Index(body, "MARKER:home|")
	if i < 0 {
		return ""
	}
	rest := body[i+len("MARKER:home|"):]
	if j := strings.Index(rest, "\n"); j >= 0 {
		rest = rest[:j]
	}
	return rest
}

func TestStickyHomeFirstPage(t *testing.T) {
	h := stickyServer(t, "a:2:{i:0;i:705;i:1;i:701;}")
	rec := hget(h, "/")
	// 705 is on page 1 and moves first; 701 is on page 2 and follows it; page 1
	// then holds eleven rows.
	want := "[P-705][P-701][P-712][P-711][P-710][P-709][P-708][P-707][P-706][P-704][P-703]"
	if got := titlesOf(rec.Body.String()); rec.Code != http.StatusOK || !strings.HasPrefix(got, want) {
		t.Fatalf("/ = %d titles %q, want prefix %q", rec.Code, got, want)
	}
}

func TestStickyHomeOtherListsUnchanged(t *testing.T) {
	plain := stickyServer(t, "")
	sticky := stickyServer(t, "a:2:{i:0;i:705;i:1;i:701;}")
	for _, path := range []string{"/?page=2", "/page/2", "/category/news", "/author/admin", "/2025/03/", "/?m=202503"} {
		a, b := hget(plain, path), hget(sticky, path)
		if a.Code != b.Code || a.Body.String() != b.Body.String() {
			t.Errorf("GET %s differs with sticky_posts set: %d vs %d", path, a.Code, b.Code)
		}
	}
}

func TestStickyHomeMalformedRendersAsToday(t *testing.T) {
	plain := stickyServer(t, "")
	for _, raw := range []string{"garbage", "a:0:{}", `a:1:{i:0;s:3:"abc";}`, "a:1:{i:0;i:99999;}"} {
		a, b := hget(plain, "/"), hget(stickyServer(t, raw), "/")
		if a.Code != b.Code || a.Body.String() != b.Body.String() {
			t.Errorf("sticky_posts %q changes /", raw)
		}
	}
}

func TestStickyHomeProtectedStaysLocked(t *testing.T) {
	h := stickyServer(t, "a:1:{i:0;i:401;}", seedProtectedPost)
	body := hget(h, "/").Body.String()
	if !strings.Contains(titlesOf(body), "[Locked Post][P-712]") {
		t.Fatalf("protected sticky not first: %.300s", titlesOf(body))
	}
	body = hget(newHierarchyServer(t, hierOpts{seed: seedAll(seedManyPosts(12), seedProtectedPost,
		seedOptions(map[string]string{"sticky_posts": "a:1:{i:0;i:401;}"}))}), "/").Body.String()
	if strings.Contains(body, protectedMarker) || strings.Contains(body, "zanzibar") {
		t.Fatalf("protected sticky leaked its body")
	}
}
