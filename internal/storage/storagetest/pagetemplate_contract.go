package storagetest

import (
	"context"
	"testing"

	"github.com/roboweaver/grimoire/internal/storage/rebind"
)

// Fixture post IDs for the page template contract, above every other fixture.
const (
	ptA       int64 = 9301 // _wp_page_template = templates/wide.php
	ptB       int64 = 9302 // the key twice: first, second
	ptC       int64 = 9303 // _thumbnail_id only
	ptD       int64 = 9304 // no meta
	ptMissing int64 = 9399 // no such post
)

// RunPageTemplateContract covers PageTemplateReader.PageTemplate: the value of
// the row's _wp_page_template meta, the lowest meta_id when the key repeats, and
// "" with no error when the key or the post is absent.
func RunPageTemplateContract(t *testing.T, newRepos NewReposWithPrefixFunc) {
	t.Helper()
	ctx := context.Background()
	repos, vendor, prefix, cleanup := newRepos(t)
	defer cleanup()
	db := repos.DB()
	insert := func(postID int64, key, value string) {
		t.Helper()
		q := rebind.Rebind(vendor, `INSERT INTO `+prefix+`postmeta (post_id, meta_key, meta_value) VALUES (?, ?, ?)`)
		if _, err := db.ExecContext(ctx, q, postID, key, value); err != nil {
			t.Fatalf("seed postmeta: %v", err)
		}
	}
	insert(ptA, "_wp_page_template", "templates/wide.php")
	insert(ptB, "_wp_page_template", "first")
	insert(ptB, "_wp_page_template", "second")
	insert(ptC, "_thumbnail_id", "5")

	cases := []struct {
		name string
		id   int64
		want string
	}{
		{"template value", ptA, "templates/wide.php"},
		{"duplicate key returns lowest meta_id", ptB, "first"},
		{"other meta key only", ptC, ""},
		{"no meta", ptD, ""},
		{"missing post", ptMissing, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := repos.PageTemplate.PageTemplate(ctx, tc.id)
			if err != nil {
				t.Fatalf("PageTemplate(%d): %v", tc.id, err)
			}
			if got != tc.want {
				t.Fatalf("PageTemplate(%d) = %q, want %q", tc.id, got, tc.want)
			}
		})
	}
}
