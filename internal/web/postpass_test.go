package web_test

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"testing"

	"github.com/roboweaver/grimoire/internal/storage/rebind"
)

// Task 1.1 — proof of the password-protection disclosure (M26 PR 1). A
// published post with a non-empty post_password must not serve its body to an
// anonymous caller. Written RED first: before the gate lands, every assertion
// below fails because the body is served.

const (
	protectedID     = 401
	protectedSlug   = "protected-post"
	protectedMarker = "LEAKMARKER-BODY"
	// protectedWords are body words that appear nowhere else in the fixtures,
	// so their presence in a response can only come from the protected body.
	protectedWords = "zanzibar quokkaquux frobnicate"
)

// seedProtectedPost inserts a published post with post_password 'secret', the
// marker body and no manual excerpt, filed under the "news" category (term
// taxonomy 20) so the category archive lists it.
func seedProtectedPost(ctx context.Context, db *sql.DB, vendor, prefix string) error {
	q := `INSERT INTO ` + prefix + `posts (` + rebind.Ident(vendor, "ID") +
		`, post_author, post_date, post_content, post_title, post_excerpt, post_status, post_name, post_type, comment_status, post_password) ` +
		`VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	if _, err := db.ExecContext(ctx, rebind.Rebind(vendor, q),
		protectedID, 1, "2024-02-01 00:00:00",
		"<p>"+protectedMarker+" "+protectedWords+"</p>", "Locked Post", "",
		"publish", protectedSlug, "post", "open", "secret"); err != nil {
		return err
	}
	_, err := db.ExecContext(ctx, rebind.Rebind(vendor,
		`INSERT INTO `+prefix+`term_relationships (object_id, term_taxonomy_id, term_order) VALUES (?, ?, ?)`),
		protectedID, 20, 0)
	return err
}

func TestPostPassLeakPublic(t *testing.T) {
	h := newTestServerSeeded(t, "", seedProtectedPost)
	for _, path := range []string{"/" + protectedSlug, "/", "/category/news"} {
		t.Run(path, func(t *testing.T) {
			rec := get(t, h, path)
			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s = %d, want 200 (setup error, not the disclosure)", path, rec.Code)
			}
			body := rec.Body.String()
			if !strings.Contains(body, "Locked Post") {
				t.Fatalf("GET %s does not show the protected post at all (setup error); body: %.300s", path, body)
			}
			for _, leak := range append([]string{protectedMarker}, strings.Fields(protectedWords)...) {
				if strings.Contains(body, leak) {
					t.Errorf("GET %s discloses protected body text %q to an anonymous caller", path, leak)
				}
			}
		})
	}
}
