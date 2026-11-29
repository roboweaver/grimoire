# M25 — REST comment write, revisions and autosaves: Design

## Overview

Three pull requests, each a working increment, no schema change and no migration in any of them:

- **PR 1 — comment update and delete.** One additive write port `domain.CommentEditor` (`Update`, `Delete`) implemented by `wprepo.CommentRepo` and contract-tested on SQLite, MySQL and PostgreSQL. `CommentService` gains `Update`, `Delete` and `SetStatus`. New handlers replace the `501` stubs on `/comments/{id}`. A new edit-context comment shape (`content.RESTCommentEdit`) and links.
- **PR 2 — revisions.** One additive read and delete port `domain.RevisionBrowser` (`ListRevisionPosts`, `AutosavesOf`, `DeleteRevision`) implemented by `wprepo.PostRepo` with a three-vendor contract test. `RevisionWriteService` gains `ListPosts` and `Delete`; the ownership check `revisionOf` is fixed. REST `GET` list, `GET` item and `DELETE` for `posts`, `pages` and registered types.
- **PR 3 — autosaves and docs.** REST autosave routes over the existing `AutosaveService`; `AutosaveService.Save` and `RevisionWriteService.Restore` sanitize through the M10a policy; the compatibility docs.

**Merge order.** M24 PR 1 (`rest_context.go`, `rest_schema.go`) merges first. M25 uses `parseRESTContext`, `restAuthStatus`, `writeRESTDenied`, `filterRESTFields`, `restSchemaDef` and `filterRESTContext` exactly as `plans/24-rest-site-endpoints/design.md` specifies them. If M25 PR 1 must merge first, its task 1.0 creates those two files from that specification and M24 PR 1 drops its task 1.2; no other change is needed. Within M25 the order is PR 1, PR 2, PR 3. PR 2 uses `content.CanEditPostRow` from PR 1, and PR 3 reuses the revision mapper and the parent resolver from PR 2.

### Grounding against grimoire at `main` `e358142`

Each line below was read from the code, not recalled.

- **Comment routing.** `registerRESTComments` (`internal/web/rest_comments.go`) registers `GET /comments`, `GET /comments/{id}`, `POST /comments`, a `restNotImplemented("rest_cannot_edit", ...)` for `PUT`/`PATCH`/`DELETE` on `/comments`, and the same stub for `POST`/`PUT`/`PATCH`/`DELETE` on `/comments/{id}`. `TestRESTCommentWriteMethods501` (`rest_apppassword_comments_test.go`) pins the stub for `PUT`/`PATCH`/`DELETE` on `/comments/1`.
- **Comment service.** `content.CommentService` (`internal/content/comments.go`) has `List`, `ByID`, `Create`, `Approve`, `Unapprove`, `MarkSpam`, `NotSpam`, `Trash`, `Untrash`, `setStatus`. `Trash` writes `_wp_trash_meta_status` and `_wp_trash_meta_time` through `domain.CommentMetaRepository.Set`, then `UpdateStatus(..., "trash")`. `Untrash` reads the previous status (default `0`), restores it, deletes both keys. There is no content update and no delete. `NewCommentService` takes no options, so the editor port is attached with a chainable method (as `WithREST` and `WithPostTrash` do on `Server`).
- **Comment storage.** `domain.CommentRepository` (`List`, `Count`, `ByID`), `domain.CommentWriter` (`Create`, `UpdateStatus`), `domain.CommentMetaRepository` (`Get`, `Set`, `ByComment`, `Delete`). `wprepo.CommentRepo` implements the first two; `commentColumns` lists 13 columns and omits `comment_type` and `comment_karma`, which the grimoire-created table does not have (`migrations/*/0003_comments_media_menus.up.sql`). `CommentRepo.UpdateStatus` does not touch `posts.comment_count`; no non-test code mentions `comment_count`.
- **Admin API.** `adminapi_comments.go` exposes `List`, and `applyCommentAction` for `approve`, `unapprove`, `spam`, `not-spam`, `trash`, `untrash`. It has no edit and no delete. Both routes are gated by `requireCapabilityJSON("moderate_comments")` (`adminroutes.go`).
- **Capabilities.** `moderate_comments` is in the editor and administrator roles only (`internal/auth/roles.go`). `auth.CanEditPostSuffix(actor, suf, status, authorID)` and `auth.CanDeletePostSuffix` take the capability suffix; `auth.CapabilitySuffix(capabilityType)` and `content.CapabilitySuffixFor(reg, typ)` produce it; `content.WritableType(reg, typ)` is true for `post`, `page` and registered types. A zero `auth.Principal` has a nil `Caps` map and `Can` returns false.
- **Revision and autosave services.** `content.RevisionWriteService` (`internal/content/revisions.go`): `List` (returns `[]domain.RevisionMeta`, no content), `Get`, `Restore`, `Snapshot`, and unexported `authorizeParent` and `revisionOf`. `content.AutosaveService` (`autosave.go`): `Save`, `Newer`, `authorizeParent`. Both `authorizeParent` return `domain.ErrNotFound` for a missing parent, an unwritable type and an unauthorized actor. `revisionOf` checks `rev.ParentID == parentID` and nothing else. `Restore` snapshots the current state, copies three fields onto the parent and calls `posts.Update`. Neither `Save` nor `Restore` sanitizes.
- **Revision storage.** `domain.RevisionWriter` (`CreateRevision`, `ListRevisions`, `RevisionByID`, `AutosaveFor`, `UpdateAutosave`, `PruneRevisions`, `DeleteRevisionsOf`), implemented by `wprepo.PostRepo` in `internal/storage/wprepo/revisions.go`. `ListRevisions` returns summaries without content, excludes `post_name LIKE '%-autosave%'`, orders by `post_modified DESC, ID DESC`. `RevisionByID` is `PostRepo.ByID` (any row). `CreateRevision` writes `post_status = 'inherit'`, `post_type = 'revision'`, names `{parent}-revision-vN` or `{parent}-autosave-v1`, and leaves `guid` empty. `storagetest/contract.go` has an inline `RevisionWriter` interface assertion and a fake `fakeRevisionWriter` exists in `internal/content/writeservices_test.go`, so `domain.RevisionWriter` is not widened.
- **Admin wiring.** `Server.WithAdminRevisions(revisions revisionAdminService, autosave autosaveAdminService)` (`adminroutes.go`) stores `s.revisions` and `s.autosave`. `buildHandler` (`cmd/grimoire/assembly.go`) builds `revisionWrite := content.NewRevisionWriteService(repos.Revisions, repos.PostWriter, -1, content.WithRevisionRegistry(deps.Registry))` and `autosave := content.NewAutosaveService(repos.Revisions, repos.PostWriter, content.WithAutosaveRegistry(deps.Registry))`, and builds the comment service on line 66 as `content.NewCommentService(repos.Comments, repos.CommentWriter, repos.CommentMeta, repos.PostWriter, content.NewBasicCommentSpamFilter(...), contentPolicy)`.
- **Post delete.** `PostWriteService.Delete` calls `DeleteRevisionsOf` when the writer implements `domain.RevisionWriter`, so deleting a post removes its revisions and autosaves. M25 adds no change there.
- **REST helpers.** `writeRESTError`, `writeRESTJSON`, `writeRESTResponse` (fires `rest.response`), `setRESTPaginationHeaders`, `parseRESTPaging` (default `per_page` 10, clamped to `restPerPageMax`), `restForceDelete` (`true` or `1`), `restDeleteEnvelope`, `restAbs`, `newRESTLinks` with `add` and `addEmbeddable`, `withEnvelope`, `requireSessionCSRFREST`, `isAppPasswordAuth`, `sessionFrom`, `PrincipalFrom`, `commentClientIP`. `restLink` has `Href` and `Embeddable` only. **None reads `context` or `_fields`** (M24 PR 1 adds them).
- **REST post helpers.** `s.restPostByID.ByID` (the `restPostByID` interface; `repos.PostWriter` in production), `restPostRoute(typ)` ("/posts", "/pages", "/"+RESTBase), `restPostBase`, `registerRESTPosts` (loops `post`, `page`), `registerRESTCustomPosts` (loops `s.registry.PostTypes()`, `pt.RESTBase`). The date layout for write bodies is `restWriteDateLayout` (`rest_posts.go`).
- **Users.** `s.restUsers` is a `domain.UserRepository` with `ByID` (absent is `domain.ErrNotFound`).
- **Sanitize.** `sanitize.Anonymous()`, `sanitize.For(principal)`, `sanitize.CommentContent`, `PostTitle`, `PostContent`, `PostExcerpt`, `Policy.Sanitize`, `sanitize.New()`. `PostWriteService` defaults its policy to `sanitize.New()` and takes `WithContentPolicy`; `CommentService.Create` shows the call shape and treats empty output as `ErrCommentEmpty`.
- **Hooks.** `restPreDispatch` fires `rest.pre_dispatch` for everything under `/wp/v2`; `writeRESTResponse` applies `rest.response`. `comment.submitted` (`content.HookCommentSubmitted`) fires from `Create` only.
- **`context`, `OPTIONS`.** No handler reads `?context` except `restUserContext` for users. No `OPTIONS` handling and no CORS header exists in `internal/web`; `OPTIONS` falls to the `MethodNotAllowed` handler in `registerREST` and answers `405 rest_no_route`.
- **Tests and harness.** `newRESTRouter`, `newAppPasswordRESTRouter` (returns the seeded `*storage.Repositories` and an Application Password helper `mintAppPassword`), `fakeSessions`, `decodeRESTErrCode`, `TestRESTIndex`, `TestRESTNamespaceIndex`, `TestRESTResponseFilterFiresOnIndexAndAppPasswordRoutes`. Contract harness: `storagetest.NewReposWithPrefixFunc`, `RunPostDependentsPurgerContract` and siblings registered in `sqlite_test.go`, `mysql_test.go`, `postgres_test.go`. Real-database checks: `test/e2e/m22_trash_realdb_test.go` with `realWPEnvDSN` and `realWPEnvPrefix`. CI runs the storage suite on both containers (`.github/workflows/ci.yml`, `GRIMOIRE_TEST_MYSQL_DSN`, `GRIMOIRE_TEST_POSTGRES_DSN`).

## Architecture

```mermaid
flowchart TD
    subgraph "PR 1: comments"
        CH[rest_comments_write.go update, delete] --> CS[content.CommentService Update, Delete, SetStatus]
        CS --> CE[domain.CommentEditor]
        CE --> CR[wprepo.CommentRepo Update, Delete]
        CS --> CW[existing Trash, Untrash, Approve, ...]
        CH --> CM[content.CommentEdit RESTCommentEdit]
    end
    subgraph "PR 2: revisions"
        RH[rest_revisions.go list, get, delete] --> RS[content.RevisionWriteService ListPosts, Delete]
        RS --> RB[domain.RevisionBrowser]
        RB --> PR[wprepo.PostRepo ListRevisionPosts, DeleteRevision]
        RH --> RM[content.RESTMapper.Revision]
    end
    subgraph "PR 3: autosaves"
        AH[rest_autosaves.go list, get, create] --> AS[content.AutosaveService Save]
        AH --> RB
        AH --> RM
        AS --> POL[sanitize.Policy]
        RS --> POL
    end
```

One request, one path: chi route, `restPreDispatch` (fires `rest.pre_dispatch`), handler, CSRF check for a session write, id parsing, lookups, capability check, validation of every field, write, reload, map, `filterRESTFields`, `writeRESTResponse` (fires `rest.response`).

## Components and Interfaces

### PR 1 — `domain.CommentEditor` and `wprepo.CommentRepo`

`internal/domain/repository.go`, next to `CommentWriter`:

```go
// CommentEditor edits and deletes comments. It is separate from CommentWriter
// so existing fakes of that interface keep compiling.
type CommentEditor interface {
    // Update writes comment_post_ID, comment_author, comment_author_email,
    // comment_author_url, comment_author_IP, comment_date, comment_date_gmt,
    // comment_content, comment_agent, comment_parent and user_id of c.ID and
    // nothing else. ErrNotFound when no row has that ID.
    Update(ctx context.Context, c Comment) error
    // Delete removes the comment, re-pointing its replies at its own parent and
    // deleting its commentmeta, in one transaction. ErrNotFound when absent.
    Delete(ctx context.Context, id int64) error
}
```

`internal/storage/wprepo/comments.go` adds `CommentRepo.Update` and `CommentRepo.Delete` and a compile-time check `_ domain.CommentEditor = (*CommentRepo)(nil)` in the existing `var (...)` block. `storage.Set` (`internal/storage/factory.go`) gains `CommentEditor domain.CommentEditor`, assigned from the same `*CommentRepo` as `Comments` and `CommentWriter` (the `comments` variable at line 175).

`Update` is one `UPDATE` with `bun.Ident` for every column name and `formatTS` for the two dates, `errNotFoundIfMissing` with an `Exists` probe (the pattern of `UpdateStatus`; MySQL reports zero affected rows for an unchanged row, so a bare `RowsAffected` test would misreport). `Delete`:

```go
return r.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
    // 1. SELECT comment_parent FROM comments WHERE comment_ID = ?   (sql.ErrNoRows -> ErrNotFound)
    // 2. UPDATE comments SET comment_parent = <parent> WHERE comment_parent = ?
    // 3. DELETE FROM commentmeta WHERE comment_id = ?
    // 4. DELETE FROM comments WHERE comment_ID = ?
})
```

It follows `PurgePostDependents` (`internal/storage/wprepo/postdependents.go`): `tx.ExecContext` with `?` placeholders and `bun.Ident` for identifiers, so the SQL text has no vendor branch. Replies keep their own status; only `comment_parent` changes.

### PR 1 — `content.CommentService`

`internal/content/comments.go` additions:

```go
// CommentPatch is a partial comment update. A nil field is left unchanged.
type CommentPatch struct {
    PostID      *int64
    Parent      *int64
    UserID      *int64   // with Author/AuthorEmail/AuthorURL filled by the caller from the user row
    Author      *string
    AuthorEmail *string
    AuthorURL   *string
    AuthorIP    *string
    Agent       *string
    Content     *string
    Date        *time.Time // sets Date and DateGMT (UTC)
}

// WithEditor attaches the edit port. Update and Delete return ErrCommentEditorUnavailable without it.
func (s *CommentService) WithEditor(e domain.CommentEditor) *CommentService

// Update validates and applies patch to comment id and returns the stored row.
func (s *CommentService) Update(ctx context.Context, actor sanitize.Writer, id int64, patch CommentPatch) (domain.Comment, error)

// Delete removes comment id permanently and returns the row as it was.
func (s *CommentService) Delete(ctx context.Context, id int64) (domain.Comment, error)

// SetStatus applies a REST status value with WordPress's handle_status_param
// semantics. changed is false for a value that equals the current status, or
// is unrecognized; neither is an error.
func (s *CommentService) SetStatus(ctx context.Context, id int64, status string) (changed bool, err error)
```

Errors (declared beside `ErrCommentsClosed`): `ErrCommentEditorUnavailable`, `ErrCommentParentInvalid`, `ErrCommentPostInvalid` and `*CommentLengthError{Code string}` (`Code` is one of the four WordPress codes of Requirement 2.7). `ErrCommentEmpty` is reused for content that sanitizes to empty.

`Update` order, with nothing written until the last step:

1. `repo.ByID` (`domain.ErrNotFound` passes through).
2. Apply `patch` to a copy. When `PostID` changes, `posts.ByID` must succeed (else `ErrCommentPostInvalid`).
3. When `Parent` is positive and differs from the stored value: `repo.ByID(parent)` must exist, have the same `PostID` (after step 2), differ from `id`, and `id` must not appear on the ancestor chain of `parent` (walk `comment_parent` with `repo.ByID`, at most 1000 hops, then `ErrCommentParentInvalid`). Else `ErrCommentParentInvalid`.
4. When `Content` is set: `policy.Sanitize(sanitize.CommentContent, actor, trimmed)`; empty output is `ErrCommentEmpty`. Policy errors pass through unchanged.
5. Length checks in byte length: author 245, email 100, URL 200, content 65525 (the limits `wp_get_comment_fields_max_lengths` returns; the capture task confirms them).
6. `editor.Update(ctx, c)`, then `repo.ByID` for the stored row.

`SetStatus` normalizes the input (`approved`, `approve`, `1` to approve; `hold`, `0` to hold; `spam`; `unspam`; `trash`; `untrash`; anything else is `changed=false`) and compares approve, hold, spam and trash against the current status through `restCommentStatus` equivalence (`"1"`, `"0"`, `"spam"`, `"trash"`). Equal means `changed=false`. `unspam` and `untrash` always run (`NotSpam` and `Untrash`), as WordPress's `wp_unspam_comment` and `wp_untrash_comment` do. It calls the existing `Approve`, `Unapprove`, `MarkSpam`, `NotSpam`, `Trash`, `Untrash`. No new status logic.

`Delete` reads `repo.ByID`, calls `editor.Delete`, returns the earlier row. It fires no hook; grimoire has no comment-delete hook, and hook breadth is M36.

### PR 1 — REST handlers, `internal/web/rest_comments_write.go` (new)

```go
func (s *Server) registerRESTCommentWrites(r chi.Router)   // called from registerRESTComments
func (s *Server) handleRESTCommentUpdate() http.HandlerFunc
func (s *Server) handleRESTCommentDelete() http.HandlerFunc
func (s *Server) canEditComment(r *http.Request, c domain.Comment, post domain.Post, postFound bool) bool
func (s *Server) mapRESTCommentEdit(r *http.Request, c domain.Comment, post domain.Post, postFound bool) (map[string]any, error)
```

`registerRESTComments` keeps the collection stubs and the `POST /comments` and `GET` routes, and changes the `/comments/{id}` loop: the four methods `POST`, `PUT`, `PATCH`, `DELETE` get the new handlers when `s.comments` has an editor (`s.comments.HasEditor()`, a one-line accessor), and the existing `501` stub otherwise (a build without the editor keeps today's answer; tests that build a `Server` by hand are unaffected).

Update flow in `handleRESTCommentUpdate`:

1. CSRF: the block from `handleRESTCommentCreate` (`isAppPasswordAuth`, `sessionFrom`, `requireSessionCSRFREST`).
2. `id` from `chi.URLParam(r, "id")`; non-positive or non-numeric is `404 rest_comment_invalid_id`.
3. `c, err := s.comments.ByID`; `ErrNotFound` is `404 rest_comment_invalid_id`; other errors `500 rest_comment_failed`.
4. Parent post: `s.restPostByID.ByID(c.PostID)` when `c.PostID != 0`; `ErrNotFound` is `404 rest_post_invalid_id`.
5. `s.canEditComment` false: `writeRESTDenied(w, r, "rest_cannot_edit", "Sorry, you are not allowed to edit this comment.")`.
6. Decode the body to `map[string]json.RawMessage` (an empty body is `{}`; malformed JSON is `400 rest_invalid_param` "Malformed request body." as `handleRESTCommentCreate` answers). Validate each known key by type into `CommentPatch`, collecting offending names in the schema order `author, author_email, author_ip, author_name, author_url, author_user_agent, content, date, date_gmt, parent, post, status, type`. Any offender is one `400 rest_invalid_param` `Invalid parameter(s): a, b`. Unknown keys (including `meta`) are ignored.
7. `type` present and not `comment`: `404 rest_comment_invalid_type`.
8. `author` present and different from `c.UserID`: when different from the caller's ID and the caller lacks `moderate_comments`, `writeRESTDenied(... "rest_comment_invalid_author", "Sorry, you are not allowed to edit 'author' for comments.")`; then `s.restUsers.ByID`, `ErrNotFound` is `400 rest_comment_author_invalid`; copy `DisplayName`, `Email`, `URL` into `Author`, `AuthorEmail`, `AuthorURL` of the patch (an explicit `author_name`, `author_email` or `author_url` in the same body wins, matching WordPress's assignment order).
9. `post` present and different: `posts.ByID` of the target (`ErrNotFound` is `403 rest_comment_invalid_post_id`), then `content.CanEditPostRow` for the caller, else `writeRESTDenied(... "rest_cannot_edit", ...)`.
10. `author_ip` is dropped from the patch unless the caller holds `moderate_comments`.
11. `s.comments.Update(ctx, sanitize.For(principal), id, patch)`. Map `ErrCommentEmpty` to `400 rest_comment_content_invalid`, `ErrCommentParentInvalid` to `400 rest_comment_invalid_parent`, `ErrCommentPostInvalid` to `403 rest_comment_invalid_post_id`, `*CommentLengthError` to `400` with its code and message "Comment field exceeds maximum length allowed.", `ErrNotFound` to `404 rest_comment_invalid_id`, anything else `500 rest_comment_failed_edit` ("Updating comment failed.").
12. `status` present: `s.comments.SetStatus`; an error is `500 rest_comment_failed_edit` ("Updating comment status failed."); `changed=false` is ignored.
13. `s.comments.ByID` again, `mapRESTCommentEdit`, `filterRESTFields`, `writeRESTResponse(w, r, 200, body)`.

Step 6 validates every field before step 11 writes, so Requirement 3.4 holds. A request that carries only `status` skips `Update` entirely (`CommentPatch` empty), which keeps the status-only path to one write.

`handleRESTCommentDelete`: CSRF; steps 2-4 as above; `canEditComment` false is `rest_cannot_delete` ("Sorry, you are not allowed to delete this comment."); `restForceDelete(r)`:

- false: `c.Status == "trash"` is `410 rest_already_trashed`; else `s.comments.Trash`, reload, `200` with `mapRESTCommentEdit`.
- true: build `previous` with `mapRESTCommentEdit`, `s.comments.Delete`, `writeRESTResponse(w, r, 200, restDeleteEnvelope(previous))`. `ErrNotFound` after the first read (a race) is `500 rest_cannot_delete` ("The comment cannot be deleted.").

`canEditComment`: `p, ok := PrincipalFrom(ctx)`; false when `!ok`; true when `p.Can("moderate_comments")`; else `postFound && content.CanEditPostRow(s.registry, p, post)`. `content.CanEditPostRow` is new (PR 2 also uses it; PR 1 adds it in `internal/content/postcaps.go`):

```go
// CanEditPostRow reports whether actor may edit the row p, using p's type to
// pick the capability family. False for a type no write service manages.
func CanEditPostRow(reg *registry.Registry, actor auth.Principal, p domain.Post) bool
// CanDeletePostRow is the delete_* counterpart.
func CanDeletePostRow(reg *registry.Registry, actor auth.Principal, p domain.Post) bool
```

Both call `WritableType` and `CapabilitySuffixFor` and then `auth.CanEditPostSuffix` or `auth.CanDeletePostSuffix` with `p.Status` and `p.Author`, the same expression `authorizeParent` evaluates. The two existing `authorizeParent` methods are not refactored to call them (no unrequested refactor); a unit test asserts the helper and `authorizeParent` agree over a capability matrix.

### PR 1 — the edit-context comment, `internal/content/rest.go`

```go
type RESTCommentContent struct {
    Rendered string `json:"rendered"`
    Raw      string `json:"raw"`
}
type RESTCommentEdit struct {
    ID              int64              `json:"id"`
    Post            int64              `json:"post"`
    Parent          int64              `json:"parent"`
    Author          int64              `json:"author"`
    AuthorName      string             `json:"author_name"`
    AuthorEmail     string             `json:"author_email"`
    AuthorURL       string             `json:"author_url"`
    AuthorIP        string             `json:"author_ip"`
    AuthorUserAgent string             `json:"author_user_agent"`
    Date            string             `json:"date"`
    DateGMT         string             `json:"date_gmt"`
    Content         RESTCommentContent `json:"content"`
    Link            string             `json:"link"`
    Status          string             `json:"status"`
    Type            string             `json:"type"`
    Meta            map[string]any     `json:"meta"`
}
func CommentEdit(c domain.Comment) RESTCommentEdit
```

`CommentEdit` is a plain function beside `Comment`. It reuses `restDate`, `restCommentStatus`, `commentLink` and the `html.EscapeString` rendering `Comment` uses; `Type` is `"comment"`; `Meta` is an empty non-nil map. The existing `RESTComment` and `Comment` are not changed.

`mapRESTCommentEdit` makes `Link` absolute with `restAbs`, builds links with `newRESTLinks`: `self` and `collection` as `mapRESTComment` does; `author` through `addEmbeddable` when `UserID != 0`; `up` through `addEmbeddable` when the post was found, carrying `post_type`; `in-reply-to` through `addEmbeddable` when `Parent != 0`. `restLink` gains `PostType string \`json:"post_type,omitempty"\``, which no existing link sets, so no existing body changes. The result goes through `withEnvelope`.

### PR 1 — schema table

M24's `restSchemaDef` and `filterRESTContext` print and filter by context. M25 adds `schemaComment` in `internal/web/rest_comments_write.go` with the properties of `RESTCommentEdit` and WordPress's contexts, so `filterRESTFields` and a later `OPTIONS` have one source:

| Property | Type | Contexts | Writable |
|---|---|---|---|
| `id` | integer | view, edit, embed | no |
| `author` | integer | view, edit, embed | yes |
| `author_email` | string, `email` | edit | yes |
| `author_ip` | string, `ip` | edit | yes (`moderate_comments`) |
| `author_name` | string | view, edit, embed | yes |
| `author_url` | string, `uri` | view, edit, embed | yes |
| `author_user_agent` | string | edit | yes |
| `content` | object (`raw` edit, `rendered` view, edit, embed) | view, edit, embed | yes |
| `date` | string, `date-time` | view, edit, embed | yes |
| `date_gmt` | string, `date-time` | view, edit | yes |
| `link` | string, `uri` | view, edit, embed | no |
| `parent` | integer, min 0 | view, edit, embed | yes |
| `post` | integer, min 0 | view, edit | yes |
| `status` | string | view, edit | yes |
| `type` | string | view, edit, embed | no |
| `meta` | object | view, edit | ignored |

Descriptions are WordPress's English strings from `get_item_schema`.

### PR 2 — `domain.RevisionBrowser` and `wprepo.PostRepo`

```go
// RevisionBrowser reads and deletes revision rows with their full content.
// It is separate from RevisionWriter so existing fakes keep compiling.
type RevisionBrowser interface {
    // ListRevisionPosts returns every revision row of parentID with all
    // columns, newest first (post_date DESC, ID DESC). Autosave rows are
    // included only when includeAutosaves is true.
    ListRevisionPosts(ctx context.Context, parentID int64, includeAutosaves bool) ([]Post, error)
    // AutosavesOf returns every autosave row of parentID, any author, newest first.
    AutosavesOf(ctx context.Context, parentID int64) ([]Post, error)
    // DeleteRevision deletes revision row id, only when its post_type is
    // 'revision' and its post_parent is parentID, with its postmeta rows, in
    // one transaction. ErrNotFound otherwise; nothing is deleted then.
    DeleteRevision(ctx context.Context, parentID, id int64) error
}
```

`internal/storage/wprepo/revisions.go` implements them on `PostRepo` with `postColumns` and the same `NOT LIKE '%-autosave%'` and `LIKE '{parent}-autosave%'` predicates `ListRevisions` and `AutosaveFor` use (so the three agree on what an autosave is). `DeleteRevision` runs `DELETE FROM postmeta WHERE post_id = ?` guarded by a subselect on the revision row, then `DELETE FROM posts WHERE ID = ? AND post_type = 'revision' AND post_parent = ?`, and returns `ErrNotFound` when no `posts` row was deleted (the delete is by key and `RowsAffected` is accurate on all three vendors for a delete). `storage.Set` gains `RevisionBrowser domain.RevisionBrowser` from the `PostRepo` that provides `Revisions`.

### PR 2 — `content.RevisionWriteService` additions

```go
// WithRevisionBrowser attaches the browse and delete port.
func WithRevisionBrowser(b domain.RevisionBrowser) RevisionOption

// ListPosts returns every revision row of parentID with content, once actor can edit the parent.
func (s *RevisionWriteService) ListPosts(ctx context.Context, actor auth.Principal, parentID int64, includeAutosaves bool) ([]domain.Post, error)

// Delete removes one revision of parentID. ErrForbidden when actor can edit but not delete the parent.
func (s *RevisionWriteService) Delete(ctx context.Context, actor auth.Principal, parentID, revisionID int64) error
```

`Delete`: `authorizeParent` (not found or not editable is `ErrNotFound`), `auth.CanDeletePostSuffix` false is `ErrForbidden`, `revisionOf` (fixed, below), `browser.DeleteRevision`. The REST handler maps the codes, so it does not rely on the `ErrNotFound` collapse for the first two (it pre-checks, see below).

**The `revisionOf` fix.** `revisionOf` additionally requires `rev.Type == "revision"`. `Get` and `Restore` inherit it. No signature changes.

`AutosaveService` gains `AutosavesOf(ctx, actor, parentID) ([]domain.Post, error)` in PR 3 (same `authorizeParent`, then `browser.AutosavesOf`), with `WithAutosaveBrowser`.

### PR 2 — REST handlers, `internal/web/rest_revisions.go` (new)

```go
type restRevisionService interface {
    ListPosts(ctx context.Context, actor auth.Principal, parentID int64, includeAutosaves bool) ([]domain.Post, error)
    Get(ctx context.Context, actor auth.Principal, parentID, revisionID int64) (domain.Post, error)
    Delete(ctx context.Context, actor auth.Principal, parentID, revisionID int64) error
}
func (s *Server) WithRESTRevisions(rev restRevisionService, auto restAutosaveService) *Server
func (s *Server) registerRESTRevisions(r chi.Router)
func (s *Server) restRevisionParent(w http.ResponseWriter, r *http.Request, typ string) (domain.Post, bool)
```

`WithRESTRevisions` sets `s.restRevisions` and `s.restAutosaves` (PR 3 adds the second interface; PR 2 passes `nil` for it). `buildHandler` calls it on the chain next to `WithAdminRevisions`, passing the same `revisionWrite` and `autosave` values. Without the call, no revision or autosave route is registered or indexed.

`registerRESTRevisions` is called from `registerREST` after `registerRESTCustomPosts`. It loops the bases: `("post", "/posts")`, `("page", "/pages")` and, when `s.registry != nil`, each `pt` of `s.registry.PostTypes()` with `"/" + pt.RESTBase`. For each it registers `GET {base}/{parent}/revisions`, `GET {base}/{parent}/revisions/{id}`, `DELETE {base}/{parent}/revisions/{id}`, and answers `501` through `restNotImplemented("rest_cannot_edit", "Writing a revision")` for `POST`/`PUT`/`PATCH` on both revision routes and for `PUT`/`PATCH`/`DELETE` on the collection, so those combinations keep the `501` that other routes use instead of chi's `405`. chi path parameters are `{parent}` and `{id}`; the chi route for a static segment `revisions` does not collide with `{id}` of the post routes because the post routes end at `/{id}`.

`restRevisionParent` is the shared first step: parse `{parent}` (non-positive is `404 rest_post_invalid_parent`), `s.restPostByID.ByID`, `ErrNotFound` or `p.Type != typ` is `404 rest_post_invalid_parent` ("Invalid post parent ID."). It returns the parent row; the capability pre-check follows in the handler with `content.CanEditPostRow` (list, get) or `CanDeletePostRow` (delete) and `writeRESTDenied`. After the pre-check the service call re-checks; its `ErrNotFound` then means the revision, not the parent.

List handler: `parseRESTContext(w, r, restCtxView, restCtxEmbed, restCtxEdit)`; the parameters of Requirement 7.3 are read with a small `parseRESTRevisionQuery(r)` that returns a struct or an error code and message. Filtering and ordering run in memory over `ListPosts` (a post has at most a few hundred revisions; retention is unlimited but the list is already read in full by `ListRevisions` today). `search` lower-cases and tests `strings.Contains` on title and content. Headers: `X-WP-Total` is the filtered count; `X-WP-TotalPages` is `ceil(total/per_page)` with `per_page`, `1` without it when total is positive, `0` when empty. Each item goes through `mapRESTRevision`, then `filterRESTContext` and `filterRESTFields`.

Item handler: `ListPosts` is not used; `Get` returns the revision (`ErrNotFound` is `404 rest_post_invalid_id` "Invalid revision ID."). The mismatch case needs to be told apart from "no such revision": the handler first calls `s.restPostByID.ByID(id)`; a row of type `revision` whose `ParentID != parent` is `404 rest_revision_parent_id_mismatch`; absent or other type is `404 rest_post_invalid_id`. Then `Get`.

Delete handler: CSRF (Requirement 1.7), parent, `CanDeletePostRow` else `rest_cannot_delete`, revision lookup as above (`rest_post_invalid_id`), `CanEditPostRow` else `rest_cannot_read`, mismatch, `restForceDelete` false is `501 rest_trash_not_supported`, then `previous` through `mapRESTRevision` in `edit` context, `s.restRevisions.Delete`, `writeRESTResponse(200, restDeleteEnvelope(previous))`. `ErrForbidden` is `rest_cannot_delete` with the auth status; `ErrNotFound` is `404 rest_post_invalid_id`; anything else `500 rest_cannot_delete`.

### PR 2 — the revision shape, `internal/content/rest.go`

```go
type RESTRevisionText struct {
    Raw      *string `json:"raw,omitempty"`
    Rendered string  `json:"rendered"`
}
type RESTRevision struct {
    Author      int64            `json:"author"`
    Date        *string          `json:"date"`
    DateGMT     *string          `json:"date_gmt"`
    GUID        RESTRevisionText `json:"guid"`
    ID          int64            `json:"id"`
    Modified    *string          `json:"modified"`
    ModifiedGMT *string          `json:"modified_gmt"`
    Parent      int64            `json:"parent"`
    Slug        string           `json:"slug"`
    Title       RESTRevisionText `json:"title"`
    Content     RESTRevisionText `json:"content"`
    Excerpt     RESTRevisionText `json:"excerpt"`
    Meta        map[string]any   `json:"meta"`
}
func (m *RESTMapper) Revision(ctx context.Context, p domain.Post, edit bool) RESTRevision
```

`edit` fills `Raw` for `guid`, `title`, `content`, `excerpt`. `Content.Rendered` is `m.renderContent(ctx, p.Content)`, the same function the post mapper uses. `Excerpt.Rendered` is `<p>` plus the stored excerpt plus `</p>`, or `""`. Dates are `*string`, `nil` for a zero time (`WordPress` prints `null` for `0000-00-00`). `view` and `edit` produce the same keys except `raw`; `embed` removes keys in `filterRESTContext` against `schemaRevision`, the property table of Requirement 9.1 (contexts as in `class-wp-rest-revisions-controller.php`). `mapRESTRevision` in `rest_revisions.go` wraps it with `_links.parent` through `newRESTLinks` and `restAbs(r, "/wp-json/wp/v2"+s.restPostRoute(parentType)+"/"+parentID)` and `withEnvelope`.

### PR 3 — autosave handlers, `internal/web/rest_autosaves.go` (new)

```go
type restAutosaveService interface {
    Save(ctx context.Context, actor auth.Principal, parentID int64, fields content.AutosaveFields) (domain.Post, error)
    AutosavesOf(ctx context.Context, actor auth.Principal, parentID int64) ([]domain.Post, error)
}
func (s *Server) registerRESTAutosaves(r chi.Router)
```

Routes per base: `GET {base}/{id}/autosaves`, `POST {base}/{id}/autosaves`, `GET {base}/{parent}/autosaves/{aid}` (chi parameter named `aid` to avoid reusing `id` with different meanings in one pattern family; the handler reads the right one). `PUT`/`PATCH`/`DELETE` on both answer `501` through `restNotImplemented`, as for revisions.

- `GET` list: `restRevisionParent`, `CanEditPostRow` else `rest_cannot_read` ("Sorry, you are not allowed to view autosaves of this post."), `AutosavesOf`, each through `mapRESTRevision` (`edit` false). `context` is validated.
- `GET` item: parent id `<= 0` is `404 rest_post_invalid_id` ("Invalid post parent ID."); permission as for a revision item; the autosave row `aid` must be of type `revision`, an autosave name, and of this parent, else `404 rest_post_no_autosave`.
- `POST`: CSRF; `{id}` missing or non-positive is `404 rest_post_invalid_id` ("Invalid item ID."); `restRevisionParent`; `CanEditPostRow` else `rest_cannot_edit`; decode `title`, `content`, `excerpt` (string or `{"raw": string}`; other types are `400 rest_invalid_param`); `s.restAutosaves.Save`; answer `200` with `mapRESTRevision(saved, edit=true)`. The saved snapshot returned by `Save` has no dates, so the handler reloads the row with `s.restPostByID.ByID(saved.ID)` (it is a `posts` row) before mapping.

`preview_link` is omitted (Open question 8). The `autosave` response is otherwise the revision shape, as in WordPress, where `prepare_item_for_response` delegates to the revisions controller.

### PR 3 — sanitization

```go
// content/autosave.go
func WithAutosavePolicy(p *sanitize.Policy) AutosaveOption
// content/revisions.go
func WithRevisionPolicy(p *sanitize.Policy) RevisionOption
```

Both constructors default `policy` to `sanitize.New()`. `Save` and `Restore` call a shared unexported `sanitizeRevisionFields(policy, writer, title, content, excerpt)` in `internal/content/revisions.go`, with `sanitize.For(actor)` and the three kinds. `buildHandler` passes `content.WithAutosavePolicy(contentPolicy)` and `content.WithRevisionPolicy(contentPolicy)` so production shares the process-wide instance (the pattern used for `WithContentPolicy`). `Save` is the only write path for autosaves, so no other site needs the change. `Snapshot` copies a post row that the post write path already sanitized, so it is unchanged.

### Extension hooks

- `rest.pre_dispatch` fires for every new route through `restPreDispatch` (they sit under the `/wp/v2` group). The payload is `RESTRequestContext{Method, Path, Principal}`; handlers do not alter it.
- `rest.response` is applied by `writeRESTResponse` on every success body: the comment object, the delete envelope `{"deleted", "previous"}`, the revision array, the single revision, the autosave array and the autosave item. A filter sees `map[string]any` or `[]any` of `map[string]any` (as `GET /comments` bodies are today) and `restDeleteEnvelope`'s `map[string]any`. Error bodies from `writeRESTError` are not filtered, as today.
- No hook is added for comment update, comment delete, revision delete or autosave save. The existing `comment.submitted` is unchanged. Hook breadth is M36.

### Capability and auth summary

| Route | Check order | Anonymous | Forbidden |
|---|---|---|---|
| `PUT`/`PATCH`/`POST /comments/{id}` | CSRF, id, comment, parent post, edit permission, field checks | `401 rest_cannot_edit` | `403 rest_cannot_edit` |
| `DELETE /comments/{id}` | CSRF, id, comment, parent post, edit permission | `401 rest_cannot_delete` | `403 rest_cannot_delete` |
| `GET .../revisions[/{id}]` | parent, `edit_post`, revision | `401 rest_cannot_read` | `403 rest_cannot_read` |
| `DELETE .../revisions/{id}` | CSRF, parent, `delete_post` on parent, revision, `edit_post`, ownership | `401 rest_cannot_delete` | `403 rest_cannot_delete` |
| `GET .../autosaves[/{id}]` | parent, `edit_post` | `401 rest_cannot_read` | `403 rest_cannot_read` |
| `POST .../autosaves` | CSRF, id, parent, `edit_post` | `401 rest_cannot_edit` | `403 rest_cannot_edit` |

The status comes from `writeRESTDenied` (M24): `401` with no principal, `403` otherwise.

## Data Models

No table, column or index is added. Rows touched:

| Table | Columns | By |
|---|---|---|
| `{prefix}comments` | `comment_post_ID`, `comment_author`, `comment_author_email`, `comment_author_url`, `comment_author_IP`, `comment_date`, `comment_date_gmt`, `comment_content`, `comment_agent`, `comment_parent`, `user_id` (update); `comment_approved` (status, existing `UpdateStatus`); the row (delete) | `CommentEditor`, `CommentWriter` |
| `{prefix}commentmeta` | `_wp_trash_meta_status`, `_wp_trash_meta_time` (trash, existing); every row of the comment (delete) | `CommentMetaRepository`, `CommentEditor.Delete` |
| `{prefix}posts` | `post_type = 'revision'` rows: read in full; deleted by ID; autosave rows: `post_title`, `post_content`, `post_excerpt`, `post_modified`, `post_modified_gmt` (existing `UpdateAutosave`) | `RevisionBrowser`, `RevisionWriter` |
| `{prefix}postmeta` | rows of a deleted revision | `RevisionBrowser.DeleteRevision` |

## Error Handling

| Condition | Status | Code | Message |
|---|---|---|---|
| Comment id invalid or absent | 404 | `rest_comment_invalid_id` | Invalid comment ID. |
| Comment's post absent | 404 | `rest_post_invalid_id` | Invalid post ID. |
| Edit not permitted | 401/403 | `rest_cannot_edit` | Sorry, you are not allowed to edit this comment. |
| Delete not permitted | 401/403 | `rest_cannot_delete` | Sorry, you are not allowed to delete this comment. |
| `author` not permitted | 401/403 | `rest_comment_invalid_author` | Sorry, you are not allowed to edit 'author' for comments. |
| `author` user absent | 400 | `rest_comment_author_invalid` | Invalid comment author ID. |
| `type` is not `comment` | 404 | `rest_comment_invalid_type` | Sorry, you are not allowed to change the comment type. |
| `post` target absent | 403 | `rest_comment_invalid_post_id` | Invalid post ID. |
| `parent` invalid (deviation) | 400 | `rest_comment_invalid_parent` | Invalid comment parent ID. |
| Content empty after sanitize | 400 | `rest_comment_content_invalid` | Invalid comment content. |
| Field too long | 400 | `comment_author_column_length`, `comment_author_email_column_length`, `comment_author_url_column_length`, `comment_content_column_length` | Comment field exceeds maximum length allowed. |
| Wrong body type | 400 | `rest_invalid_param` | Invalid parameter(s): names |
| Malformed JSON | 400 | `rest_invalid_param` | Malformed request body. |
| Update failed | 500 | `rest_comment_failed_edit` | Updating comment failed. |
| Status change failed | 500 | `rest_comment_failed_edit` | Updating comment status failed. |
| Comment already trashed | 410 | `rest_already_trashed` | The comment has already been trashed. |
| Delete failed | 500 | `rest_cannot_delete` | The comment cannot be deleted. |
| Session without CSRF token | 403 | `rest_forbidden` | Sorry, you are not allowed to do that. (existing `requireSessionCSRFREST`) |
| Revision parent invalid or wrong type | 404 | `rest_post_invalid_parent` | Invalid post parent ID. |
| Revision list not permitted | 401/403 | `rest_cannot_read` | Sorry, you are not allowed to view revisions of this post. |
| Revision delete not permitted | 401/403 | `rest_cannot_delete` | Sorry, you are not allowed to delete revisions of this post. |
| Revision absent or not a revision | 404 | `rest_post_invalid_id` | Invalid revision ID. |
| Revision of another parent | 404 | `rest_revision_parent_id_mismatch` | The revision does not belong to the specified parent with id of "N" |
| Revision delete without force | 501 | `rest_trash_not_supported` | Revisions do not support trashing. Set 'force=true' to delete. |
| Revision delete failed | 500 | `rest_cannot_delete` | The post cannot be deleted. |
| `orderby=include` without `include` | 400 | `rest_orderby_include_missing_include` | You need to define an include parameter to order by include. |
| `orderby=relevance` without `search` | 400 | `rest_no_search_term_defined` | You need to define a search term to order by relevance. |
| `context` not allowed | 400 | `rest_invalid_param` | Invalid parameter(s): context |
| Autosave list not permitted | 401/403 | `rest_cannot_read` | Sorry, you are not allowed to view autosaves of this post. |
| Autosave create not permitted | 401/403 | `rest_cannot_edit` | Sorry, you are not allowed to edit this post. |
| Autosave item absent | 404 | `rest_post_no_autosave` | There is no autosave revision for this post. |
| Autosave id missing | 404 | `rest_post_invalid_id` | Invalid item ID. |

Only these codes are new to `internal/web`; `rest_forbidden`, `rest_invalid_param`, `rest_post_invalid_id` already exist. The body shape is the flat `{code, message, data: {status}}` of `writeRESTError`; `data.params` (WordPress adds it to `rest_invalid_param`) is not sent, consistent with every existing handler.

## Testing Strategy

- **Unit (`internal/content`).** `comments_update_test.go`: `Update` per field, nil patch fields unchanged, sanitization tiers (anonymous author tier A, editor tier C), empty-after-sanitize, parent rules (self, descendant, other post, missing), length limits at the boundary byte, post move to a missing post, `SetStatus` table (every alias, same-status no-op, `unspam`/`untrash` always run, unknown value), `Delete` returns the earlier row. `postcaps_test.go`: `CanEditPostRow` and `authorizeParent` agree over a capability matrix for `post`, `page` and a registered type with `capability_type`. `revisions_test.go`: `revisionOf` rejects a row of type `page` with the right `post_parent` (the failing case first), `Delete` ownership and `ErrForbidden`, `ListPosts` includes or excludes autosaves. `autosave_test.go`: sanitization of three fields, default policy, restore sanitization.
- **Handler (`internal/web`).** `rest_comments_write_test.go`: capability matrix over anonymous, subscriber, author who owns the post, author who does not, editor, administrator for update and delete; the 404-before-401 order; every error row of the table; `PUT`, `PATCH` and `POST` equivalence; partial update leaves other fields; `status` alias table; field edits plus status in one request; `author` rules; trashing a trashed comment `410`; `force=true` envelope and re-parenting through the real SQLite store; CSRF for a session, skipped for an Application Password; `_fields`; `rest.response` filter sees the body. `TestRESTCommentWriteMethods501` is replaced by a test that pins `501` on the collection `PUT`/`PATCH`/`DELETE` only. `rest_revisions_test.go` and `rest_autosaves_test.go` cover the routes of Requirements 7-10 for `posts`, `pages` and a registered type, wrong-type parent, a child page used as a revision ID (404), query parameters, headers, context values, and the autosave never changing the parent row (assert `post_content` and `post_modified` before and after).
- **Contract (`internal/storage/storagetest`).** `RunCommentEditorContract` (`commentedit_contract.go`): `Update` writes the named columns and leaves `comment_approved` and every other row untouched, `Update` on a missing ID, `Delete` re-parents replies, deletes the meta of the comment only, leaves other comments, a missing ID deletes nothing, the mixed-case column names survive PostgreSQL. `RunRevisionBrowserContract` (`revisionbrowse_contract.go`): `ListRevisionPosts` with and without autosaves, order, other parents' rows excluded, `AutosavesOf` across two authors, `DeleteRevision` removes the row and its postmeta, refuses a row of another type or another parent. Both take `NewReposWithPrefixFunc` and are registered in `sqlite_test.go`, `mysql_test.go`, `postgres_test.go` (the `TestSQLite…`, `TestMySQL…`, `TestPostgres…` triples of the other contracts).
- **Wiring (`cmd/grimoire`).** `assembly_rest_comments_test.go` (PR 1) drives `buildHandler`: `PUT /wp-json/wp/v2/comments/{id}` with an Application Password answers `200`, and `DELETE ...?force=true` removes the row. `assembly_rest_revisions_test.go` (PR 2, extended in PR 3) proves `GET /posts/{id}/revisions`, `DELETE ...?force=true` and `POST /posts/{id}/autosaves` through the real assembly, and that an autosave of markup the caller may not write is stored sanitized.
- **Golden JSON.** Captured, privacy-redacted WordPress output goes to `internal/web/testdata/wp/` beside M24's files: `comment_edit.json` (update response), `comment_delete_force.json`, `revision_view.json`, `revision_edit.json`, `autosave_edit.json`, each with an entry in `provenance.json`. Tests compare after replacing the site URL and volatile IDs; they compare key set and order, types, and the `_links` keys, not body text that depends on WordPress's `the_content` filters. `TestBuiltinGolden` must stay green with no `-update`: no response it drives changes.
- **Real database.** `test/e2e/m25_realdb_test.go`: read-only census with `GRIMOIRE_TEST_WP_DSN` and `GRIMOIRE_TEST_WP_PREFIX` (skips without the DSN, validates the prefix as `m22_trash_realdb_test.go` does). For every comment it maps `CommentEdit` and for up to N parents it reads `ListRevisionPosts`, `AutosavesOf` and maps `Revision`, requiring no error and no panic on zero dates (`0000-00-00 00:00:00`), `comment_approved` values outside the four known (`post-trashed`), and `guid` values of any shape. Nothing is written.
- **Cross-vendor.** PR 1 and PR 2 each run the whole storage suite on throwaway MySQL 8.0 and PostgreSQL 16 containers before merge (commands in `tasks.md`), and CI runs the same suite.
- **Property tests.** `testing/quick`, seeded, in the style of `internal/sanitize`: P1 deleting a comment keeps every other comment's row unchanged except re-pointed `comment_parent`; P2 `SetStatus` then reading back yields the requested status for every recognized value; P3 an `Update` with an empty patch changes no column.

## Delivery

Three pull requests, in order, each with its own gate (`tasks.md`). Rollback of any PR is a revert: no migration, no config key, no data written in a new shape. The comment `501` stubs remain in place for a binary built without the editor port, so a partial rollout cannot expose a route whose port is missing.

## Decisions awaiting sign-off

The eleven open questions in `requirements.md` each have a default that the tasks implement. Questions that change a task: 1 (none if "no"), 2 (task 12.2), 3 (task 2.2), 4 (task 3.2), 5 (tasks 7.2, 8.2), 6 (none; a note), 7 (none), 8 (task 12.2), 9 (tasks 3.2, 8.2), 10 (tasks 2.2, 8.2), 11 (none).

## Risks

- **The comment `Delete` re-parent and the `Update` cycle walk run extra queries.** The walk is bounded at 1000 hops and runs only when `parent` changes. A comment with thousands of replies re-parents in one `UPDATE`.
- **Capturing WordPress output.** No running WordPress was queried while writing this plan. The revision `guid`, the exact `excerpt.rendered` whitespace, the length limits and the revision `date` source are read from code. The capture tasks (3.1b, 8.1b, 12.1b) settle them before golden files are final; if no capture is possible, the PR description says so and the tests rely on this document.
- **`edit_comment` semantics.** An author can edit and trash comments on their own posts. This is WordPress's rule, but it is new behavior for grimoire's REST surface (the admin API requires `moderate_comments`). The two surfaces now differ; the docs say so.
- **Admin restore behavior changes.** The `revisionOf` fix makes the admin `Get` and `Restore` answer `404` for a non-revision row it used to serve. Any caller relying on that was relying on a defect; the admin SPA only passes IDs from `List`.
- **Sanitizing restore.** A restore by a caller without `unfiltered_html` strips markup that an earlier, unsanitized autosave held. That is the intended effect; a revision created from a tier C editor's post and restored by a tier B author loses unfiltered markup. The docs state it.
- **`include` and `exclude` in memory.** Large revision sets are not expected. If a site has thousands of revisions on one post, the list loads all rows; the repository can add a limit later without changing the REST contract.
- **Index growth.** `restRouteIndex` gains three route groups per base. For a site with many registered types the index grows linearly; the existing index does the same per type.
- **Real-site data.** Imported WordPress comments may carry `comment_type` values (`pingback`, `trackback`) that the response prints as `comment`, and revision rows with `0000-00-00` dates. The real-database check covers the second; the first is a documented gap.

## Traceability

| Requirement | Design section |
|---|---|
| 1, 2, 3, 4 | PR 1 REST handlers; `CommentService`; Error Handling |
| 5 | PR 1 edit-context comment; schema table; Extension hooks |
| 6 | PR 1 `CommentEditor`; Data Models; Testing (contract) |
| 7, 8, 9 | PR 2 `RevisionBrowser`; services; REST handlers; revision shape |
| 10 | PR 3 autosave handlers |
| 11 | PR 3 sanitization |
| 12 | Components (index in each PR), Extension hooks, `tasks.md` documentation tasks |
