package web_test

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/roboweaver/grimoire/internal/storage/rebind"
)

// seedOptions replaces the named options with the given values.
func seedOptions(opts map[string]string) seedFunc {
	return func(ctx context.Context, db *sql.DB, vendor, prefix string) error {
		for k, v := range opts {
			if _, err := db.ExecContext(ctx, rebind.Rebind(vendor,
				`DELETE FROM `+prefix+`options WHERE option_name = ?`), k); err != nil {
				return err
			}
			if _, err := db.ExecContext(ctx, rebind.Rebind(vendor,
				`INSERT INTO `+prefix+`options (option_name, option_value, autoload) VALUES (?, ?, ?)`), k, v, "yes"); err != nil {
				return err
			}
		}
		return nil
	}
}

// seedRows inserts one row per spec.
type rowSpec struct {
	id             int64
	slug, typ      string
	status, date   string
	parent         int64
	title, content string
}

func seedRows(rows ...rowSpec) seedFunc {
	return func(ctx context.Context, db *sql.DB, vendor, prefix string) error {
		q := `INSERT INTO ` + prefix + `posts (` + rebind.Ident(vendor, "ID") +
			`, post_author, post_date, post_content, post_title, post_excerpt, post_status, post_name, post_type, comment_status, post_parent) ` +
			`VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
		for _, r := range rows {
			date := r.date
			if date == "" {
				date = "2025-01-01 00:00:00"
			}
			if _, err := db.ExecContext(ctx, rebind.Rebind(vendor, q), r.id, 1, date, r.content, r.title, "",
				r.status, r.slug, r.typ, "closed", r.parent); err != nil {
				return err
			}
		}
		return nil
	}
}

// seedAll runs the seeds in order.
func seedAll(fs ...seedFunc) seedFunc {
	return func(ctx context.Context, db *sql.DB, vendor, prefix string) error {
		for _, f := range fs {
			if err := f(ctx, db, vendor, prefix); err != nil {
				return err
			}
		}
		return nil
	}
}

// seedManyPosts adds n published posts P-<id> with ids 700+i, dated one day
// apart in March 2025, so the highest id is the newest.
func seedManyPosts(n int) seedFunc {
	var rows []rowSpec
	for i := 1; i <= n; i++ {
		id := int64(700 + i)
		rows = append(rows, rowSpec{id: id, slug: fmt.Sprintf("p-%d", id), typ: "post", status: "publish",
			date: fmt.Sprintf("2025-03-%02d 00:00:00", i), title: fmt.Sprintf("P-%d", id), content: "<p>body</p>"})
	}
	return seedRows(rows...)
}

const (
	frontBody = "FRONTPAGE-BODY-TEXT"
	blogBody  = "BLOGPAGE-BODY-TEXT"
)

// frontRows are the pages the front page tests need: 601 a child of the
// seeded about page (5), 602 the posts page, 603 a draft, 604 trashed.
func frontRows() seedFunc {
	return seedRows(
		rowSpec{id: 601, slug: "team", typ: "page", status: "publish", parent: 5, title: "Team", content: "<p>" + frontBody + "</p>"},
		rowSpec{id: 602, slug: "blog", typ: "page", status: "publish", title: "Blog", content: "<p>" + blogBody + "</p>"},
		rowSpec{id: 603, slug: "draft-page", typ: "page", status: "draft", title: "Draft", content: "<p>draft</p>"},
		rowSpec{id: 604, slug: "trashed-page", typ: "page", status: "trash", title: "Trashed", content: "<p>trashed</p>"},
	)
}

func staticFront(frontID, postsID string) seedFunc {
	o := map[string]string{"show_on_front": "page", "page_on_front": frontID}
	if postsID != "" {
		o["page_for_posts"] = postsID
	}
	return seedOptions(o)
}

func TestFrontPageStaticRendersAtRoot(t *testing.T) {
	files := map[string]string{"page.tmpl": marker("page")}
	for _, pages := range []bool{false, true} {
		t.Run(fmt.Sprintf("pages=%v", pages), func(t *testing.T) {
			h := newHierarchyServer(t, hierOpts{files: files, pages: pages, seed: seedAll(frontRows(), staticFront("5", ""))})
			wantMarker(t, h, "/", "page")
			if rec := hget(h, "/page/2"); rec.Code != http.StatusNotFound {
				t.Errorf("/page/2 = %d, want 404", rec.Code)
			}
		})
	}
}

func TestFrontPageBodyAndTemplatePreference(t *testing.T) {
	h := newHierarchyServer(t, hierOpts{
		files: map[string]string{"page.tmpl": `{{define "content"}}MARKER:page|{{.Post.Content}}{{end}}`},
		seed:  seedAll(frontRows(), staticFront("602", "")),
	})
	rec := hget(h, "/")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), blogBody) {
		t.Fatalf("/ = %d, want the front page body: %.300s", rec.Code, rec.Body.String())
	}
	h = newHierarchyServer(t, hierOpts{
		files: map[string]string{"page.tmpl": marker("page"), "front-page.tmpl": marker("front-page")},
		seed:  seedAll(frontRows(), staticFront("5", "")),
	})
	wantMarker(t, h, "/", "front-page")
}

func TestFrontPageOwnPathRedirects(t *testing.T) {
	for _, pages := range []bool{false, true} {
		t.Run(fmt.Sprintf("pages=%v", pages), func(t *testing.T) {
			h := newHierarchyServer(t, hierOpts{pages: pages, seed: seedAll(frontRows(), staticFront("5", ""))})
			paths := []string{"/about?x=1"}
			if pages {
				paths = append(paths, "/about/?x=1")
			}
			for _, path := range paths {
				rec := hget(h, path)
				if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != "/?x=1" {
					t.Errorf("GET %s = %d Location %q, want 301 /?x=1", path, rec.Code, rec.Header().Get("Location"))
				}
			}
		})
	}
}

func TestFrontPageNestedRedirectsToRoot(t *testing.T) {
	files := map[string]string{"page.tmpl": marker("page")}
	h := newHierarchyServer(t, hierOpts{files: files, pages: true, seed: seedAll(frontRows(), staticFront("601", ""))})
	wantMarker(t, h, "/", "page")
	for _, path := range []string{"/about/team", "/team"} {
		rec := hget(h, path)
		if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != "/" {
			t.Errorf("GET %s = %d Location %q, want 301 /", path, rec.Code, rec.Header().Get("Location"))
		}
	}
}

func TestFrontPostsPage(t *testing.T) {
	home := `{{define "content"}}MARKER:home|{{range .Posts}}[{{.Title}}]{{end}}|PREV:{{.PrevURL}}|NEXT:{{.NextURL}}{{end}}`
	h := newHierarchyServer(t, hierOpts{
		files: map[string]string{"home.tmpl": home}, pages: true,
		seed: seedAll(frontRows(), seedManyPosts(12), staticFront("5", "602")),
	})
	rec := hget(h, "/blog")
	body := rec.Body.String()
	if rec.Code != http.StatusOK || markerTail(body) == "" || !strings.Contains(body, "NEXT:/blog?page=2") || !strings.Contains(body, "[P-712]") {
		t.Fatalf("/blog/ = %d: %.400s", rec.Code, body)
	}
	if strings.Contains(body, blogBody) {
		t.Errorf("posts page printed its own body")
	}
	rec = hget(h, "/blog?page=2")
	body = rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "PREV:/blog|") || strings.Contains(body, "[P-712]") {
		t.Fatalf("/blog?page=2 = %d: %.400s", rec.Code, body)
	}
	if rec := hget(h, "/blog?page=99"); rec.Code != http.StatusNotFound {
		t.Errorf("/blog?page=99 = %d, want 404", rec.Code)
	}
}

func TestFrontPostsPageFallsBackToIndex(t *testing.T) {
	h := newHierarchyServer(t, hierOpts{
		files: map[string]string{"index.tmpl": marker("index")}, pages: true,
		seed: seedAll(frontRows(), staticFront("5", "602")),
	})
	wantMarker(t, h, "/blog", "index")
}

func TestFrontPageInvalidFallsBackToList(t *testing.T) {
	files := map[string]string{"home.tmpl": marker("home"), "page.tmpl": marker("page")}
	for name, id := range map[string]string{"draft": "603", "trashed": "604", "missing": "9999", "not a page": "1", "garbage": "abc"} {
		t.Run(name, func(t *testing.T) {
			h := newHierarchyServer(t, hierOpts{files: files, seed: seedAll(frontRows(), staticFront(id, ""))})
			wantMarker(t, h, "/", "home")
		})
	}
}

func TestFrontPageListCandidateOrder(t *testing.T) {
	all := map[string]string{"front-page.tmpl": marker("front-page"), "home.tmpl": marker("home"), "index.tmpl": marker("index")}
	h := newHierarchyServer(t, hierOpts{files: all})
	wantMarker(t, h, "/", "front-page")
	delete(all, "front-page.tmpl")
	wantMarker(t, newHierarchyServer(t, hierOpts{files: all}), "/", "home")
	delete(all, "home.tmpl")
	wantMarker(t, newHierarchyServer(t, hierOpts{files: all}), "/", "index")
}

func TestFrontPageProtectedStaysLocked(t *testing.T) {
	files := map[string]string{"page.tmpl": `{{define "content"}}MARKER:page|BODY[{{.Post.Content}}]LOCKED[{{.Post.Locked}}]{{end}}`}
	h := newHierarchyServer(t, hierOpts{files: files, seed: seedAll(seedProtectedPage, staticFront("402", ""))})
	rec := hget(h, "/")
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "BODY[]LOCKED[true]") {
		t.Fatalf("/ = %d: %.300s", rec.Code, body)
	}
	if strings.Contains(body, protectedMarker) || strings.Contains(body, "zanzibar") {
		t.Fatalf("protected front page leaked its body")
	}
}
