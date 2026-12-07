package content

import (
	"context"
	"errors"
	"testing"

	"github.com/roboweaver/grimoire/internal/auth"
	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/roboweaver/grimoire/internal/sanitize"
)

// --- RevisionWriteService.Snapshot (task 2.1) --------------------------------

// TestRevisionSnapshotCreatesRevisionFromPreUpdateState asserts Snapshot
// creates a (non-autosave) revision row from the given pre-update post and
// actor ID, with no pruning when no max is configured (Req 1.1-1.3).
func TestRevisionSnapshotCreatesRevisionFromPreUpdateState(t *testing.T) {
	rw := &fakeRevisionWriter{}
	svc := NewRevisionWriteService(rw, nil, -1) // unset/unlimited

	cur := domain.Post{ID: 9, Title: "Before", Content: "Old content", Excerpt: "Old excerpt"}
	if err := svc.Snapshot(context.Background(), cur, 5); err != nil {
		t.Fatalf("snapshot: %v", err)
	}

	if len(rw.createRevisionCalls) != 1 {
		t.Fatalf("CreateRevision calls = %d, want 1", len(rw.createRevisionCalls))
	}
	call := rw.createRevisionCalls[0]
	if call.parentID != 9 {
		t.Errorf("parentID = %d, want 9", call.parentID)
	}
	if call.authorID != 5 {
		t.Errorf("authorID = %d, want 5", call.authorID)
	}
	if call.autosave {
		t.Error("autosave = true, want false for a manual-save snapshot")
	}
	if call.snapshot.Title != "Before" || call.snapshot.Content != "Old content" || call.snapshot.Excerpt != "Old excerpt" {
		t.Errorf("snapshot = %+v, want the pre-update cur", call.snapshot)
	}
}

// TestRevisionSnapshotPrunesOldestWhenMaxExceeded asserts that when a
// positive maxPerPost is configured, Snapshot creates the new revision and
// then prunes via PruneRevisions(ctx, parentID, maxPerPost) so the count
// never exceeds the configured max (Req 5.1-5.2).
func TestRevisionSnapshotPrunesOldestWhenMaxExceeded(t *testing.T) {
	rw := &fakeRevisionWriter{}
	svc := NewRevisionWriteService(rw, nil, 3)

	cur := domain.Post{ID: 9}
	if err := svc.Snapshot(context.Background(), cur, 5); err != nil {
		t.Fatalf("snapshot: %v", err)
	}

	if len(rw.pruneRevisionsCalls) != 1 {
		t.Fatalf("PruneRevisions calls = %d, want 1", len(rw.pruneRevisionsCalls))
	}
	prune := rw.pruneRevisionsCalls[0]
	if prune.parentID != 9 || prune.keep != 3 {
		t.Errorf("prune call = %+v, want {parentID:9 keep:3}", prune)
	}
}

// TestRevisionSnapshotZeroMaxDisablesRevisioning asserts that a maxPerPost of
// exactly 0 disables revisioning entirely for future saves: Snapshot must not
// call CreateRevision (or PruneRevisions) at all (Req 5.3).
func TestRevisionSnapshotZeroMaxDisablesRevisioning(t *testing.T) {
	rw := &fakeRevisionWriter{}
	svc := NewRevisionWriteService(rw, nil, 0)

	if err := svc.Snapshot(context.Background(), domain.Post{ID: 9}, 5); err != nil {
		t.Fatalf("snapshot: %v", err)
	}

	if len(rw.createRevisionCalls) != 0 {
		t.Errorf("CreateRevision calls = %d, want 0 when maxPerPost=0", len(rw.createRevisionCalls))
	}
	if len(rw.pruneRevisionsCalls) != 0 {
		t.Errorf("PruneRevisions calls = %d, want 0 when maxPerPost=0", len(rw.pruneRevisionsCalls))
	}
}

// TestRevisionSnapshotNegativeMaxNeverPrunes asserts that an unset/negative
// maxPerPost still creates the revision but never prunes (unlimited
// retention).
func TestRevisionSnapshotNegativeMaxNeverPrunes(t *testing.T) {
	rw := &fakeRevisionWriter{}
	svc := NewRevisionWriteService(rw, nil, -1)

	if err := svc.Snapshot(context.Background(), domain.Post{ID: 9}, 5); err != nil {
		t.Fatalf("snapshot: %v", err)
	}

	if len(rw.createRevisionCalls) != 1 {
		t.Errorf("CreateRevision calls = %d, want 1", len(rw.createRevisionCalls))
	}
	if len(rw.pruneRevisionsCalls) != 0 {
		t.Errorf("PruneRevisions calls = %d, want 0 when maxPerPost is negative/unset", len(rw.pruneRevisionsCalls))
	}
}

// --- RevisionWriteService.List/Get/Restore (task 2.2) -----------------------
//
// Req 2.5: List/Get/Restore must never leak whether a permission failure or a
// missing/mismatched record caused the rejection -- both collapse to the same
// domain.ErrNotFound so internal/web maps them uniformly to 404.

// TestRevisionListReturnsRevisionsWhenAuthorized asserts List loads the
// parent post for the auth check and, once authorized, returns whatever
// ListRevisions reports.
func TestRevisionListReturnsRevisionsWhenAuthorized(t *testing.T) {
	posts := &fakePostWriter{store: map[int64]domain.Post{
		9: {ID: 9, Type: "post", Status: "draft", Author: 5},
	}}
	want := []domain.RevisionMeta{{ID: 10, Author: 5}}
	rw := &fakeRevisionWriter{listRevisions: want}
	svc := NewRevisionWriteService(rw, posts, -1)

	got, err := svc.List(context.Background(), actor(auth.RoleAuthor, 5), 9)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(got) != 1 || got[0].ID != 10 {
		t.Errorf("List() = %+v, want %+v", got, want)
	}
}

// TestRevisionListReturnsNotFoundWhenParentMissing asserts a missing parent
// post yields domain.ErrNotFound (existence is not leaked to unauthenticated
// callers via a different error shape).
func TestRevisionListReturnsNotFoundWhenParentMissing(t *testing.T) {
	posts := &fakePostWriter{store: map[int64]domain.Post{}}
	rw := &fakeRevisionWriter{}
	svc := NewRevisionWriteService(rw, posts, -1)

	_, err := svc.List(context.Background(), actor(auth.RoleAuthor, 5), 9)
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("List() err = %v, want domain.ErrNotFound", err)
	}
}

// TestRevisionListReturnsNotFoundWhenUnauthorized asserts that failing
// auth.CanEditPost against the parent post returns the SAME domain.ErrNotFound
// as a missing parent -- never a distinct forbidden error (Req 2.5).
func TestRevisionListReturnsNotFoundWhenUnauthorized(t *testing.T) {
	posts := &fakePostWriter{store: map[int64]domain.Post{
		9: {ID: 9, Type: "post", Status: "publish", Author: 5},
	}}
	rw := &fakeRevisionWriter{}
	svc := NewRevisionWriteService(rw, posts, -1)

	// Contributor may edit their own drafts but not another author's
	// published post.
	_, err := svc.List(context.Background(), actor(auth.RoleContributor, 999), 9)
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("List() err = %v, want domain.ErrNotFound", err)
	}
}

// TestRevisionGetReturnsRevisionWhenAuthorized asserts Get returns the full
// revision snapshot once the parent-post auth check passes.
func TestRevisionGetReturnsRevisionWhenAuthorized(t *testing.T) {
	posts := &fakePostWriter{store: map[int64]domain.Post{
		9: {ID: 9, Type: "post", Status: "draft", Author: 5},
	}}
	want := domain.Post{ID: 10, ParentID: 9, Type: "revision", Title: "Old title"}
	rw := &fakeRevisionWriter{revisionByID: want}
	svc := NewRevisionWriteService(rw, posts, -1)

	got, err := svc.Get(context.Background(), actor(auth.RoleAuthor, 5), 9, 10)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Title != "Old title" {
		t.Errorf("Get() = %+v, want %+v", got, want)
	}
}

// TestRevisionGetReturnsNotFoundWhenUnauthorized mirrors the List case.
func TestRevisionGetReturnsNotFoundWhenUnauthorized(t *testing.T) {
	posts := &fakePostWriter{store: map[int64]domain.Post{
		9: {ID: 9, Type: "post", Status: "publish", Author: 5},
	}}
	rw := &fakeRevisionWriter{revisionByID: domain.Post{ID: 10, ParentID: 9, Type: "revision"}}
	svc := NewRevisionWriteService(rw, posts, -1)

	_, err := svc.Get(context.Background(), actor(auth.RoleContributor, 999), 9, 10)
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("Get() err = %v, want domain.ErrNotFound", err)
	}
}

// TestRevisionGetReturnsNotFoundWhenRevisionBelongsToDifferentParent asserts
// that a revisionId which does not belong to the given parentId returns
// domain.ErrNotFound -- indistinguishable from "no such revision" (Req 2.5).
func TestRevisionGetReturnsNotFoundWhenRevisionBelongsToDifferentParent(t *testing.T) {
	posts := &fakePostWriter{store: map[int64]domain.Post{
		9: {ID: 9, Type: "post", Status: "draft", Author: 5},
	}}
	// revision 10 actually belongs to parent 77, not 9.
	rw := &fakeRevisionWriter{revisionByID: domain.Post{ID: 10, ParentID: 77, Type: "revision"}}
	svc := NewRevisionWriteService(rw, posts, -1)

	_, err := svc.Get(context.Background(), actor(auth.RoleAuthor, 5), 9, 10)
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("Get() err = %v, want domain.ErrNotFound", err)
	}
}

// TestRevisionRestoreSnapshotsCurrentStateBeforeApplyingRevision asserts
// Restore (a) snapshots the post's current pre-restore state as a new
// revision via Snapshot -- reusing Phase 1's create+prune logic rather than
// duplicating it -- and (b) only after that persists the named revision's
// title/content/excerpt onto the post (Req 2.3).
func TestRevisionRestoreSnapshotsCurrentStateBeforeApplyingRevision(t *testing.T) {
	posts := &fakePostWriter{store: map[int64]domain.Post{
		9: {ID: 9, Type: "post", Status: "draft", Author: 5, Title: "Current title", Content: "Current content", Excerpt: "Current excerpt"},
	}}
	rw := &fakeRevisionWriter{
		revisionByID: domain.Post{ID: 10, ParentID: 9, Type: "revision", Title: "Old title", Content: "Old content", Excerpt: "Old excerpt"},
	}
	svc := NewRevisionWriteService(rw, posts, 3)

	got, err := svc.Restore(context.Background(), actor(auth.RoleAuthor, 5), 9, 10)
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}

	// (a) the CURRENT state was snapshotted before any mutation.
	if len(rw.createRevisionCalls) != 1 {
		t.Fatalf("CreateRevision calls = %d, want 1", len(rw.createRevisionCalls))
	}
	snap := rw.createRevisionCalls[0]
	if snap.snapshot.Title != "Current title" || snap.snapshot.Content != "Current content" || snap.snapshot.Excerpt != "Current excerpt" {
		t.Errorf("pre-restore snapshot = %+v, want the CURRENT post state", snap.snapshot)
	}
	if snap.authorID != 5 {
		t.Errorf("pre-restore snapshot authorID = %d, want 5 (the restoring actor)", snap.authorID)
	}
	// Snapshot's own pruning logic (task 2.1) is reused, not duplicated.
	if len(rw.pruneRevisionsCalls) != 1 {
		t.Errorf("PruneRevisions calls = %d, want 1 (via Snapshot's existing maxPerPost logic)", len(rw.pruneRevisionsCalls))
	}

	// (b) the named revision's fields were applied and persisted.
	if posts.updated == nil {
		t.Fatal("posts.Update was never called")
	}
	if posts.updated.Title != "Old title" || posts.updated.Content != "Old content" || posts.updated.Excerpt != "Old excerpt" {
		t.Errorf("persisted post = %+v, want the restored revision's fields", posts.updated)
	}
	if got.Title != "Old title" {
		t.Errorf("Restore() returned = %+v, want the restored post", got)
	}
}

// TestRevisionRestoreReturnsNotFoundWhenUnauthorized mirrors List/Get.
func TestRevisionRestoreReturnsNotFoundWhenUnauthorized(t *testing.T) {
	posts := &fakePostWriter{store: map[int64]domain.Post{
		9: {ID: 9, Type: "post", Status: "publish", Author: 5},
	}}
	rw := &fakeRevisionWriter{revisionByID: domain.Post{ID: 10, ParentID: 9, Type: "revision"}}
	svc := NewRevisionWriteService(rw, posts, -1)

	_, err := svc.Restore(context.Background(), actor(auth.RoleContributor, 999), 9, 10)
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("Restore() err = %v, want domain.ErrNotFound", err)
	}
	if len(rw.createRevisionCalls) != 0 {
		t.Error("Restore must not snapshot/mutate anything when unauthorized")
	}
	if posts.updated != nil {
		t.Error("Restore must not persist anything when unauthorized")
	}
}

// TestRevisionRestoreReturnsNotFoundWhenRevisionBelongsToDifferentParent
// mirrors the Get case: a revisionId that isn't a revision of parentId is
// indistinguishable from "no such revision" (Req 2.5).
func TestRevisionRestoreReturnsNotFoundWhenRevisionBelongsToDifferentParent(t *testing.T) {
	posts := &fakePostWriter{store: map[int64]domain.Post{
		9: {ID: 9, Type: "post", Status: "draft", Author: 5},
	}}
	rw := &fakeRevisionWriter{revisionByID: domain.Post{ID: 10, ParentID: 77, Type: "revision"}}
	svc := NewRevisionWriteService(rw, posts, -1)

	_, err := svc.Restore(context.Background(), actor(auth.RoleAuthor, 5), 9, 10)
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("Restore() err = %v, want domain.ErrNotFound", err)
	}
	if len(rw.createRevisionCalls) != 0 {
		t.Error("Restore must not snapshot/mutate anything on a parent mismatch")
	}
}

// --- RevisionWriteService ownership fix, ListPosts, Delete (M25 PR 2) --------

// fakeRevisionBrowser records DeleteRevision calls and serves canned rows.
type fakeRevisionBrowser struct {
	list        []domain.Post
	autosaves   []domain.Post
	listErr     error
	listCalls   []bool // includeAutosaves per call
	deleteErr   error
	deleteCalls []struct{ parentID, id int64 }
}

func (f *fakeRevisionBrowser) ListRevisionPosts(_ context.Context, _ int64, includeAutosaves bool) ([]domain.Post, error) {
	f.listCalls = append(f.listCalls, includeAutosaves)
	return f.list, f.listErr
}
func (f *fakeRevisionBrowser) AutosavesOf(context.Context, int64) ([]domain.Post, error) {
	return f.autosaves, nil
}
func (f *fakeRevisionBrowser) DeleteRevision(_ context.Context, parentID, id int64) error {
	f.deleteCalls = append(f.deleteCalls, struct{ parentID, id int64 }{parentID, id})
	return f.deleteErr
}

func revisionBrowseSetup(rev domain.Post) (*fakePostWriter, *fakeRevisionWriter, *fakeRevisionBrowser, *RevisionWriteService) {
	posts := &fakePostWriter{store: map[int64]domain.Post{
		9: {ID: 9, Type: "post", Status: "draft", Author: 5},
	}}
	rw := &fakeRevisionWriter{revisionByID: rev}
	rb := &fakeRevisionBrowser{}
	return posts, rw, rb, NewRevisionWriteService(rw, posts, -1, WithRevisionBrowser(rb))
}

// A child page or attachment whose post_parent equals the parent is not a
// revision: Get and Restore answer ErrNotFound and Restore writes nothing.
func TestRevisionGetAndRestoreRejectNonRevisionRow(t *testing.T) {
	for _, typ := range []string{"page", "attachment", ""} {
		posts, rw, _, svc := revisionBrowseSetup(domain.Post{ID: 10, ParentID: 9, Type: typ, Title: "child"})
		if _, err := svc.Get(context.Background(), actor(auth.RoleAuthor, 5), 9, 10); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("type %q: Get err = %v, want ErrNotFound", typ, err)
		}
		if _, err := svc.Restore(context.Background(), actor(auth.RoleAuthor, 5), 9, 10); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("type %q: Restore err = %v, want ErrNotFound", typ, err)
		}
		if posts.updated != nil || len(rw.createRevisionCalls) != 0 {
			t.Errorf("type %q: Restore wrote (updated=%v, snapshots=%d)", typ, posts.updated, len(rw.createRevisionCalls))
		}
	}
}

func TestRevisionGetStillServesARealRevision(t *testing.T) {
	_, _, _, svc := revisionBrowseSetup(domain.Post{ID: 10, ParentID: 9, Type: "revision", Title: "r"})
	got, err := svc.Get(context.Background(), actor(auth.RoleAuthor, 5), 9, 10)
	if err != nil || got.Title != "r" {
		t.Fatalf("Get = %+v, %v", got, err)
	}
}

func TestRevisionListPostsReturnsRowsForEditor(t *testing.T) {
	_, _, rb, svc := revisionBrowseSetup(domain.Post{})
	rb.list = []domain.Post{{ID: 12, Content: "c"}, {ID: 11}}
	for _, autosaves := range []bool{false, true} {
		got, err := svc.ListPosts(context.Background(), actor(auth.RoleAuthor, 5), 9, autosaves)
		if err != nil || len(got) != 2 || got[0].Content != "c" {
			t.Fatalf("ListPosts(%v) = %+v, %v", autosaves, got, err)
		}
	}
	if len(rb.listCalls) != 2 || rb.listCalls[0] || !rb.listCalls[1] {
		t.Errorf("includeAutosaves passed = %v, want [false true]", rb.listCalls)
	}
}

func TestRevisionListPostsNotFoundWhenCallerCannotEdit(t *testing.T) {
	_, _, rb, svc := revisionBrowseSetup(domain.Post{})
	for _, autosaves := range []bool{false, true} {
		_, err := svc.ListPosts(context.Background(), actor(auth.RoleSubscriber, 999), 9, autosaves)
		if !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("ListPosts(%v) err = %v, want ErrNotFound", autosaves, err)
		}
	}
	if len(rb.listCalls) != 0 {
		t.Errorf("browser called %d times for a caller who cannot edit", len(rb.listCalls))
	}
}

func TestRevisionDeleteAllowsEditor(t *testing.T) {
	_, _, rb, svc := revisionBrowseSetup(domain.Post{ID: 10, ParentID: 9, Type: "revision"})
	if err := svc.Delete(context.Background(), actor(auth.RoleEditor, 1), 9, 10); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if len(rb.deleteCalls) != 1 || rb.deleteCalls[0].parentID != 9 || rb.deleteCalls[0].id != 10 {
		t.Errorf("DeleteRevision calls = %+v", rb.deleteCalls)
	}
}

func TestRevisionDeleteAutosaveRow(t *testing.T) {
	_, _, rb, svc := revisionBrowseSetup(domain.Post{ID: 10, ParentID: 9, Type: "revision", Slug: "9-autosave-v1"})
	if err := svc.Delete(context.Background(), actor(auth.RoleEditor, 1), 9, 10); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if len(rb.deleteCalls) != 1 {
		t.Errorf("DeleteRevision calls = %d, want 1", len(rb.deleteCalls))
	}
}

// A caller who can edit but not delete the parent gets ErrForbidden and
// nothing is deleted.
func TestRevisionDeleteForbiddenWhenCanEditButNotDelete(t *testing.T) {
	_, _, rb, svc := revisionBrowseSetup(domain.Post{ID: 10, ParentID: 9, Type: "revision"})
	p := auth.Principal{UserID: 5, Login: "u", Caps: map[string]bool{"edit_posts": true}}
	if err := svc.Delete(context.Background(), p, 9, 10); !errors.Is(err, ErrForbidden) {
		t.Fatalf("Delete err = %v, want ErrForbidden", err)
	}
	if len(rb.deleteCalls) != 0 {
		t.Errorf("DeleteRevision called %d times", len(rb.deleteCalls))
	}
}

func TestRevisionDeleteNotFoundCases(t *testing.T) {
	cases := map[string]domain.Post{
		"another parent":   {ID: 10, ParentID: 77, Type: "revision"},
		"non-revision row": {ID: 10, ParentID: 9, Type: "page"},
	}
	for name, rev := range cases {
		_, _, rb, svc := revisionBrowseSetup(rev)
		if err := svc.Delete(context.Background(), actor(auth.RoleEditor, 1), 9, 10); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("%s: err = %v, want ErrNotFound", name, err)
		}
		if len(rb.deleteCalls) != 0 {
			t.Errorf("%s: DeleteRevision called", name)
		}
	}
}

func TestRevisionDeleteNotFoundWhenCallerCannotEditParent(t *testing.T) {
	_, _, rb, svc := revisionBrowseSetup(domain.Post{ID: 10, ParentID: 9, Type: "revision"})
	if err := svc.Delete(context.Background(), actor(auth.RoleSubscriber, 999), 9, 10); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	if len(rb.deleteCalls) != 0 {
		t.Error("DeleteRevision called")
	}
}

func TestRevisionBrowserUnavailable(t *testing.T) {
	posts := &fakePostWriter{store: map[int64]domain.Post{9: {ID: 9, Type: "post", Status: "draft", Author: 5}}}
	svc := NewRevisionWriteService(&fakeRevisionWriter{}, posts, -1)
	if _, err := svc.ListPosts(context.Background(), actor(auth.RoleEditor, 1), 9, false); !errors.Is(err, ErrRevisionBrowserUnavailable) {
		t.Errorf("ListPosts err = %v, want ErrRevisionBrowserUnavailable", err)
	}
	if err := svc.Delete(context.Background(), actor(auth.RoleEditor, 1), 9, 10); !errors.Is(err, ErrRevisionBrowserUnavailable) {
		t.Errorf("Delete err = %v, want ErrRevisionBrowserUnavailable", err)
	}
}

// --- M25 PR 3: Restore sanitizes (Req 11.2) ----------------------------------

func restoreDirtySetup() (*fakePostWriter, *fakeRevisionWriter) {
	posts := &fakePostWriter{store: map[int64]domain.Post{
		9: {ID: 9, Type: "post", Status: "draft", Author: 5, Title: "Current", Content: "<p>cur</p>"},
	}}
	rw := &fakeRevisionWriter{
		revisionByID: domain.Post{ID: 10, ParentID: 9, Type: "revision", Title: "<b>Old</b>", Content: "<script>alert(1)</script><em>x</em>", Excerpt: "<script>e</script>ex"},
	}
	return posts, rw
}

func TestRevisionRestoreSanitizesWithoutUnfilteredHTML(t *testing.T) {
	posts, rw := restoreDirtySetup()
	svc := NewRevisionWriteService(rw, posts, 3)
	if _, err := svc.Restore(context.Background(), actor(auth.RoleAuthor, 5), 9, 10); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if posts.updated == nil || posts.updated.Content != "<em>x</em>" || posts.updated.Title != "Old" || posts.updated.Excerpt != "ex" {
		t.Fatalf("persisted = %+v, want sanitized title, content and excerpt", posts.updated)
	}
	if snap := rw.createRevisionCalls[0].snapshot; snap.Content != "<p>cur</p>" || snap.Title != "Current" {
		t.Fatalf("pre-restore snapshot = %+v, want it unchanged", snap)
	}
}

func TestRevisionRestoreKeepsMarkupWithUnfilteredHTML(t *testing.T) {
	posts, rw := restoreDirtySetup()
	svc := NewRevisionWriteService(rw, posts, 3, WithRevisionPolicy(sanitize.New()))
	if _, err := svc.Restore(context.Background(), actor(auth.RoleEditor, 5), 9, 10); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if posts.updated.Content != "<script>alert(1)</script><em>x</em>" {
		t.Fatalf("persisted content = %q, want byte-identical", posts.updated.Content)
	}
}

func TestRevisionRestorePolicyErrorAbortsBeforeUpdate(t *testing.T) {
	posts, rw := restoreDirtySetup()
	boom := errors.New("policy boom")
	svc := NewRevisionWriteService(rw, posts, 3)
	svc.sanitizeFn = func(sanitize.FieldKind, sanitize.Writer, string) (string, error) { return "", boom }
	if _, err := svc.Restore(context.Background(), actor(auth.RoleAuthor, 5), 9, 10); !errors.Is(err, boom) {
		t.Fatalf("Restore err = %v, want policy error", err)
	}
	if posts.updated != nil {
		t.Fatalf("posts.Update ran after a policy error: %+v", posts.updated)
	}
}

func TestAutosaveServiceAutosavesOf(t *testing.T) {
	posts := &fakePostWriter{store: map[int64]domain.Post{9: {ID: 9, Type: "post", Status: "draft", Author: 5}}}
	rb := &fakeRevisionBrowser{autosaves: []domain.Post{{ID: 20}, {ID: 21}}}
	svc := NewAutosaveService(&fakeRevisionWriter{}, posts, WithAutosaveBrowser(rb))
	got, err := svc.AutosavesOf(context.Background(), actor(auth.RoleAuthor, 5), 9)
	if err != nil || len(got) != 2 {
		t.Fatalf("AutosavesOf = %v, %v, want 2 rows", got, err)
	}
	if _, err := svc.AutosavesOf(context.Background(), actor(auth.RoleAuthor, 6), 9); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("other author err = %v, want ErrNotFound", err)
	}
	bare := NewAutosaveService(&fakeRevisionWriter{}, posts)
	if _, err := bare.AutosavesOf(context.Background(), actor(auth.RoleAuthor, 5), 9); !errors.Is(err, ErrRevisionBrowserUnavailable) {
		t.Fatalf("no browser err = %v, want ErrRevisionBrowserUnavailable", err)
	}
}
