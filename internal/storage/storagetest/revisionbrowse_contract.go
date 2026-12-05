package storagetest

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/roboweaver/grimoire/internal/storage"
	"github.com/roboweaver/grimoire/internal/storage/rebind"
)

// RunRevisionBrowserContract covers domain.RevisionBrowser: ListRevisionPosts
// returns full revision rows newest first and only autosaves when asked
// (Req 7.3), AutosavesOf returns the autosave rows of any author, and
// DeleteRevision removes one revision and its postmeta only when the row is a
// revision of the named parent (Req 8.4, 9.5).
func RunRevisionBrowserContract(t *testing.T, newRepos NewReposWithPrefixFunc) {
	t.Helper()
	ctx := context.Background()

	type fixture struct {
		repos   *storage.Repositories
		db      *sql.DB
		vendor  string
		prefix  string
		p, q    int64
		revs    []int64 // revisions of P, oldest first
		autoA   int64   // autosave of P by author 7
		autoB   int64   // autosave of P by author 8
		qRev    int64
		child   int64
		cleanup func()
	}
	setup := func(t *testing.T) *fixture {
		t.Helper()
		repos, vendor, prefix, cleanup := newRepos(t)
		f := &fixture{repos: repos, db: repos.DB(), vendor: vendor, prefix: prefix, cleanup: cleanup}
		exec := func(q string, args ...any) {
			t.Helper()
			if _, err := f.db.ExecContext(ctx, rebind.Rebind(vendor, q), args...); err != nil {
				t.Fatalf("seed %q: %v", q, err)
			}
		}
		mk := func(title, typ string, parent int64) int64 {
			t.Helper()
			id, err := repos.PostWriter.Create(ctx, domain.Post{
				Author: 1, Date: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), Title: title, Content: title + " body",
				Excerpt: title + " excerpt", Status: "publish", Slug: title, Type: typ, CommentStatus: "open", ParentID: parent,
			})
			if err != nil {
				t.Fatalf("create %s: %v", title, err)
			}
			return id
		}
		f.p = mk("rb-p", "post", 0)
		f.q = mk("rb-q", "post", 0)
		f.child = mk("rb-child", "page", f.p)
		at := func(id int64, ts string) {
			exec(`UPDATE `+prefix+`posts SET post_date = ?, post_modified = ? WHERE `+rebind.Ident(vendor, "ID")+` = ?`, ts, ts, id)
		}
		for i, ts := range []string{"2021-01-01 00:00:00", "2021-01-02 00:00:00", "2021-01-03 00:00:00"} {
			id, err := repos.Revisions.CreateRevision(ctx, f.p, 5, domain.Post{Title: "rev", Content: "c" + string(rune('1'+i)), Excerpt: "e"}, false)
			if err != nil {
				t.Fatalf("CreateRevision: %v", err)
			}
			at(id, ts)
			f.revs = append(f.revs, id)
		}
		var err error
		if f.autoA, err = repos.Revisions.CreateRevision(ctx, f.p, 7, domain.Post{Title: "autoA"}, true); err != nil {
			t.Fatalf("CreateRevision autosave A: %v", err)
		}
		if f.autoB, err = repos.Revisions.CreateRevision(ctx, f.p, 8, domain.Post{Title: "autoB"}, true); err != nil {
			t.Fatalf("CreateRevision autosave B: %v", err)
		}
		at(f.autoA, "2021-02-01 00:00:00")
		at(f.autoB, "2021-02-02 00:00:00")
		if f.qRev, err = repos.Revisions.CreateRevision(ctx, f.q, 5, domain.Post{Title: "qrev"}, false); err != nil {
			t.Fatalf("CreateRevision Q: %v", err)
		}
		exec(`INSERT INTO `+prefix+`postmeta (post_id, meta_key, meta_value) VALUES (?, ?, ?)`, f.revs[1], "rb_meta", "v")
		exec(`INSERT INTO `+prefix+`postmeta (post_id, meta_key, meta_value) VALUES (?, ?, ?)`, f.revs[2], "rb_meta", "v")
		return f
	}
	ids := func(ps []domain.Post) []int64 {
		out := make([]int64, len(ps))
		for i, p := range ps {
			out[i] = p.ID
		}
		return out
	}
	equal := func(a, b []int64) bool {
		if len(a) != len(b) {
			return false
		}
		for i := range a {
			if a[i] != b[i] {
				return false
			}
		}
		return true
	}
	exists := func(t *testing.T, f *fixture, id int64) bool {
		t.Helper()
		return pdCount(ctx, t, f.db, f.vendor, `SELECT COUNT(*) FROM `+f.prefix+`posts WHERE `+rebind.Ident(f.vendor, "ID")+` = ?`, id) == 1
	}
	metaCount := func(t *testing.T, f *fixture, id int64) int {
		t.Helper()
		return pdCount(ctx, t, f.db, f.vendor, `SELECT COUNT(*) FROM `+f.prefix+`postmeta WHERE post_id = ?`, id)
	}

	t.Run("ListRevisionPosts without autosaves returns the revisions newest first", func(t *testing.T) {
		f := setup(t)
		defer f.cleanup()
		got, err := f.repos.RevisionBrowser.ListRevisionPosts(ctx, f.p, false)
		if err != nil {
			t.Fatalf("ListRevisionPosts: %v", err)
		}
		want := []int64{f.revs[2], f.revs[1], f.revs[0]}
		if !equal(ids(got), want) {
			t.Fatalf("ids = %v, want %v", ids(got), want)
		}
		top := got[0]
		if top.Title != "rev" || top.Content != "c3" || top.Excerpt != "e" || top.Author != 5 ||
			top.ParentID != f.p || top.Type != "revision" || top.Slug == "" {
			t.Errorf("row fields wrong: %+v", top)
		}
		if !top.Date.Equal(time.Date(2021, 1, 3, 0, 0, 0, 0, time.UTC)) || !top.Modified.Equal(top.Date) {
			t.Errorf("Date/Modified = %v / %v", top.Date, top.Modified)
		}
	})
	t.Run("ListRevisionPosts with autosaves also returns both autosaves", func(t *testing.T) {
		f := setup(t)
		defer f.cleanup()
		got, err := f.repos.RevisionBrowser.ListRevisionPosts(ctx, f.p, true)
		if err != nil {
			t.Fatalf("ListRevisionPosts: %v", err)
		}
		want := []int64{f.autoB, f.autoA, f.revs[2], f.revs[1], f.revs[0]}
		if !equal(ids(got), want) {
			t.Fatalf("ids = %v, want %v", ids(got), want)
		}
	})
	t.Run("AutosavesOf returns exactly the autosave rows of any author", func(t *testing.T) {
		f := setup(t)
		defer f.cleanup()
		got, err := f.repos.RevisionBrowser.AutosavesOf(ctx, f.p)
		if err != nil {
			t.Fatalf("AutosavesOf: %v", err)
		}
		if want := []int64{f.autoB, f.autoA}; !equal(ids(got), want) {
			t.Fatalf("ids = %v, want %v", ids(got), want)
		}
	})
	t.Run("AutosavesOf with none is an empty slice", func(t *testing.T) {
		f := setup(t)
		defer f.cleanup()
		got, err := f.repos.RevisionBrowser.AutosavesOf(ctx, f.q)
		if err != nil {
			t.Fatalf("AutosavesOf: %v", err)
		}
		if got == nil || len(got) != 0 {
			t.Errorf("got %#v, want empty non-nil slice", got)
		}
	})
	t.Run("DeleteRevision removes the row and its postmeta only", func(t *testing.T) {
		f := setup(t)
		defer f.cleanup()
		if err := f.repos.RevisionBrowser.DeleteRevision(ctx, f.p, f.revs[1]); err != nil {
			t.Fatalf("DeleteRevision: %v", err)
		}
		if exists(t, f, f.revs[1]) {
			t.Error("revision row still present")
		}
		if n := metaCount(t, f, f.revs[1]); n != 0 {
			t.Errorf("postmeta of deleted revision = %d, want 0", n)
		}
		for _, id := range []int64{f.revs[0], f.revs[2], f.autoA, f.autoB, f.qRev} {
			if !exists(t, f, id) {
				t.Errorf("row %d was deleted", id)
			}
		}
		if n := metaCount(t, f, f.revs[2]); n != 1 {
			t.Errorf("postmeta of other revision = %d, want 1", n)
		}
	})
	notFound := func(name string, del func(f *fixture) (int64, int64)) {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			defer f.cleanup()
			parent, id := del(f)
			before := pdCount(ctx, t, f.db, f.vendor, `SELECT COUNT(*) FROM `+f.prefix+`posts`)
			beforeMeta := pdCount(ctx, t, f.db, f.vendor, `SELECT COUNT(*) FROM `+f.prefix+`postmeta`)
			if err := f.repos.RevisionBrowser.DeleteRevision(ctx, parent, id); !errors.Is(err, domain.ErrNotFound) {
				t.Fatalf("err = %v, want ErrNotFound", err)
			}
			if n := pdCount(ctx, t, f.db, f.vendor, `SELECT COUNT(*) FROM `+f.prefix+`posts`); n != before {
				t.Errorf("posts rows %d -> %d, want unchanged", before, n)
			}
			if n := pdCount(ctx, t, f.db, f.vendor, `SELECT COUNT(*) FROM `+f.prefix+`postmeta`); n != beforeMeta {
				t.Errorf("postmeta rows %d -> %d, want unchanged", beforeMeta, n)
			}
		})
	}
	notFound("DeleteRevision of a child page is ErrNotFound", func(f *fixture) (int64, int64) { return f.p, f.child })
	notFound("DeleteRevision under another parent is ErrNotFound", func(f *fixture) (int64, int64) { return f.q, f.revs[0] })
	notFound("DeleteRevision of a missing id is ErrNotFound", func(f *fixture) (int64, int64) { return f.p, 999999 })
	t.Run("DeleteRevision of an autosave row succeeds", func(t *testing.T) {
		f := setup(t)
		defer f.cleanup()
		if err := f.repos.RevisionBrowser.DeleteRevision(ctx, f.p, f.autoA); err != nil {
			t.Fatalf("DeleteRevision: %v", err)
		}
		if exists(t, f, f.autoA) || !exists(t, f, f.autoB) {
			t.Error("wrong autosave rows remain")
		}
	})
}
