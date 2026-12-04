package storagetest

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/roboweaver/grimoire/internal/storage"
	"github.com/roboweaver/grimoire/internal/storage/rebind"
)

// Fixture ids for the comment-editor contract. They sit above the ids the other
// contracts use so the seeded rows never collide with SeedFixtures.
const (
	ceA    int64 = 9301 // top-level comment
	ceB    int64 = 9302 // reply to A
	ceC    int64 = 9303 // reply to B
	ceD    int64 = 9304 // reply to B
	ceE    int64 = 9305 // unrelated comment with commentmeta
	cePost int64 = 9300
)

// RunCommentEditorContract covers domain.CommentEditor: Update writes the
// eleven editable columns and never comment_approved (Req 6.1), a missing row
// is ErrNotFound and an unchanged row is not (6.2), Delete re-points replies at
// the deleted comment's own parent and removes its commentmeta in one
// transaction (6.3, 6.4).
func RunCommentEditorContract(t *testing.T, newRepos NewReposWithPrefixFunc) {
	t.Helper()
	ctx := context.Background()

	setup := func(t *testing.T) (repos *storage.Repositories, db *sql.DB, vendor, prefix string, cleanup func()) {
		t.Helper()
		repos, vendor, prefix, cleanup = newRepos(t)
		db = repos.DB()
		seedCommentEdit(ctx, t, db, vendor, prefix)
		return repos, db, vendor, prefix, cleanup
	}
	byID := func(t *testing.T, repos *storage.Repositories, id int64) domain.Comment {
		t.Helper()
		c, err := repos.Comments.ByID(ctx, id)
		if err != nil {
			t.Fatalf("ByID(%d): %v", id, err)
		}
		return c
	}
	metaCount := func(t *testing.T, db *sql.DB, vendor, prefix string, id int64) int {
		t.Helper()
		return pdCount(ctx, t, db, vendor, `SELECT COUNT(*) FROM `+prefix+`commentmeta WHERE comment_id = ?`, id)
	}

	t.Run("Update writes the eleven editable columns and leaves comment_approved", func(t *testing.T) {
		repos, _, _, _, cleanup := setup(t)
		defer cleanup()
		beforeOthers := map[int64]domain.Comment{}
		for _, id := range []int64{ceB, ceC, ceD, ceE} {
			beforeOthers[id] = byID(t, repos, id)
		}
		want := byID(t, repos, ceA)
		want.PostID = 1
		want.Author = "New Author"
		want.AuthorEmail = "new@example.test"
		want.AuthorURL = "https://new.example.test/"
		want.AuthorIP = "203.0.113.9"
		want.Date = time.Date(2021, 5, 6, 7, 8, 9, 0, time.UTC)
		want.DateGMT = time.Date(2021, 5, 6, 5, 8, 9, 0, time.UTC)
		want.Content = "edited <b>content</b>"
		want.Agent = "Contract/1.0"
		want.Parent = ceE
		want.UserID = 7
		if err := repos.CommentEditor.Update(ctx, want); err != nil {
			t.Fatalf("Update: %v", err)
		}
		got := byID(t, repos, ceA)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("stored comment:\n got  %+v\n want %+v", got, want)
		}
		if got.Status != "1" {
			t.Errorf("comment_approved = %q, want 1 (unchanged)", got.Status)
		}
		for id, before := range beforeOthers {
			if after := byID(t, repos, id); !reflect.DeepEqual(after, before) {
				t.Errorf("comment %d changed:\n before %+v\n after  %+v", id, before, after)
			}
		}
	})

	t.Run("Update ignores a changed Status on the struct", func(t *testing.T) {
		repos, _, _, _, cleanup := setup(t)
		defer cleanup()
		c := byID(t, repos, ceA)
		c.Status = "spam"
		c.Content = "still edited"
		if err := repos.CommentEditor.Update(ctx, c); err != nil {
			t.Fatalf("Update: %v", err)
		}
		got := byID(t, repos, ceA)
		if got.Status != "1" {
			t.Errorf("comment_approved = %q, want 1", got.Status)
		}
		if got.Content != "still edited" {
			t.Errorf("content = %q, want the edit applied", got.Content)
		}
	})

	t.Run("Update of a missing comment is ErrNotFound", func(t *testing.T) {
		repos, _, _, _, cleanup := setup(t)
		defer cleanup()
		err := repos.CommentEditor.Update(ctx, domain.Comment{ID: 99999, Content: "x"})
		if !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("Update(99999) = %v, want ErrNotFound", err)
		}
	})

	t.Run("Update with identical values succeeds", func(t *testing.T) {
		repos, _, _, _, cleanup := setup(t)
		defer cleanup()
		c := byID(t, repos, ceA)
		if err := repos.CommentEditor.Update(ctx, c); err != nil {
			t.Fatalf("Update with unchanged values: %v (MySQL reports 0 affected rows; that is not an error)", err)
		}
		if got := byID(t, repos, ceA); !reflect.DeepEqual(got, c) {
			t.Errorf("row changed:\n got  %+v\n want %+v", got, c)
		}
	})

	t.Run("Delete re-points replies at the parent and removes only its meta", func(t *testing.T) {
		repos, db, vendor, prefix, cleanup := setup(t)
		defer cleanup()
		beforeA, beforeC, beforeD, beforeE := byID(t, repos, ceA), byID(t, repos, ceC), byID(t, repos, ceD), byID(t, repos, ceE)
		metaA, metaE := metaCount(t, db, vendor, prefix, ceA), metaCount(t, db, vendor, prefix, ceE)
		if n := metaCount(t, db, vendor, prefix, ceB); n != 2 {
			t.Fatalf("seed: commentmeta of B = %d, want 2", n)
		}
		if err := repos.CommentEditor.Delete(ctx, ceB); err != nil {
			t.Fatalf("Delete(B): %v", err)
		}
		if _, err := repos.Comments.ByID(ctx, ceB); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("ByID(B) after delete = %v, want ErrNotFound", err)
		}
		if n := metaCount(t, db, vendor, prefix, ceB); n != 0 {
			t.Errorf("commentmeta of B = %d, want 0", n)
		}
		if n := metaCount(t, db, vendor, prefix, ceA); n != metaA {
			t.Errorf("commentmeta of A = %d, want %d", n, metaA)
		}
		if n := metaCount(t, db, vendor, prefix, ceE); n != metaE {
			t.Errorf("commentmeta of E = %d, want %d", n, metaE)
		}
		for name, c := range map[string]struct {
			id     int64
			before domain.Comment
		}{"C": {ceC, beforeC}, "D": {ceD, beforeD}} {
			want := c.before
			want.Parent = ceA
			if got := byID(t, repos, c.id); !reflect.DeepEqual(got, want) {
				t.Errorf("reply %s:\n got  %+v\n want %+v (only comment_parent changes)", name, got, want)
			}
		}
		if got := byID(t, repos, ceA); !reflect.DeepEqual(got, beforeA) {
			t.Errorf("A changed: %+v -> %+v", beforeA, got)
		}
		if got := byID(t, repos, ceE); !reflect.DeepEqual(got, beforeE) {
			t.Errorf("E changed: %+v -> %+v", beforeE, got)
		}
	})

	t.Run("Delete of a top-level comment sets its replies' parent to 0", func(t *testing.T) {
		repos, _, _, _, cleanup := setup(t)
		defer cleanup()
		if err := repos.CommentEditor.Delete(ctx, ceA); err != nil {
			t.Fatalf("Delete(A): %v", err)
		}
		if got := byID(t, repos, ceB).Parent; got != 0 {
			t.Errorf("B.Parent = %d, want 0", got)
		}
		if got := byID(t, repos, ceC).Parent; got != ceB {
			t.Errorf("C.Parent = %d, want %d (unchanged)", got, ceB)
		}
	})

	t.Run("Delete of a missing comment is ErrNotFound and deletes nothing", func(t *testing.T) {
		repos, db, vendor, prefix, cleanup := setup(t)
		defer cleanup()
		beforeC := pdCount(ctx, t, db, vendor, `SELECT COUNT(*) FROM `+prefix+`comments`)
		beforeM := pdCount(ctx, t, db, vendor, `SELECT COUNT(*) FROM `+prefix+`commentmeta`)
		if err := repos.CommentEditor.Delete(ctx, 99999); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("Delete(99999) = %v, want ErrNotFound", err)
		}
		if n := pdCount(ctx, t, db, vendor, `SELECT COUNT(*) FROM `+prefix+`comments`); n != beforeC {
			t.Errorf("comments = %d, want %d", n, beforeC)
		}
		if n := pdCount(ctx, t, db, vendor, `SELECT COUNT(*) FROM `+prefix+`commentmeta`); n != beforeM {
			t.Errorf("commentmeta = %d, want %d", n, beforeM)
		}
	})

	t.Run("mixed-case unicode and 4-byte text round-trips through Update", func(t *testing.T) {
		repos, _, _, _, cleanup := setup(t)
		defer cleanup()
		c := byID(t, repos, ceE)
		c.Author = "Ünï-code Ñame"
		c.Content = "Ünï-code 😀 text"
		c.AuthorURL = "https://exämple.test/😀"
		if err := repos.CommentEditor.Update(ctx, c); err != nil {
			t.Fatalf("Update: %v", err)
		}
		if got := byID(t, repos, ceE); !reflect.DeepEqual(got, c) {
			t.Errorf("round trip:\n got  %+v\n want %+v", got, c)
		}
	})
}

// seedCommentEdit inserts the reply chain A <- B <- {C, D}, the unrelated E, and
// commentmeta on A, B (two rows) and E.
func seedCommentEdit(ctx context.Context, t *testing.T, db *sql.DB, vendor, prefix string) {
	t.Helper()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, rebind.Rebind(vendor, q), args...); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	comment := func(id, parent, userID int64, approved string) {
		t.Helper()
		exec(commentInsert(vendor, prefix), id, cePost, "Author", "a@example.test", "https://a.example.test/", "198.51.100.7",
			"2000-01-01 00:00:00", "2000-01-01 00:00:00", "original content", approved, "Seed/1.0", parent, userID)
	}
	comment(ceA, 0, 0, "1")
	comment(ceB, ceA, 3, "0")
	comment(ceC, ceB, 0, "spam")
	comment(ceD, ceB, 0, "1")
	comment(ceE, 0, 0, "1")
	meta := func(id int64, k, v string) {
		t.Helper()
		exec(`INSERT INTO `+prefix+`commentmeta (comment_id, meta_key, meta_value) VALUES (?, ?, ?)`, id, k, v)
	}
	meta(ceA, "ce_a", "v")
	meta(ceB, "_wp_trash_meta_status", "1")
	meta(ceB, "x", "y")
	meta(ceE, "k", "v")
}
