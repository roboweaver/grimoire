# Implementation Plan: M25 — REST comment write, revisions and autosaves

## Overview

> **Serve comment update and delete, post revisions and autosaves over `wp/v2`, with WordPress's field sets, capability rules and error codes.** No schema change, no migration, no new third-party dependency, no configuration key. Two additive storage ports (`domain.CommentEditor`, `domain.RevisionBrowser`), each with a three-vendor contract test.
>
> **Three pull requests, each a complete increment, each with its own wiring test and final gate.**
>
> | PR | Phases | Increment |
> |---|---|---|
> | 1 (comment update and delete) | 1-5 | `domain.CommentEditor`, `wprepo.CommentRepo.Update`/`Delete`, three-vendor contract, `content.CommentService.Update`/`Delete`/`SetStatus`, `content.CanEditPostRow`, `content.CommentEdit`, `PUT`/`PATCH`/`POST`/`DELETE /comments/{id}`, index, wiring test, docs, gate |
> | 2 (revisions) | 6-10 | `domain.RevisionBrowser`, `wprepo.PostRepo` methods, three-vendor contract, `revisionOf` fix, `RevisionWriteService.ListPosts`/`Delete`, `RESTMapper.Revision`, `GET` list and item, `DELETE`, `WithRESTRevisions`, wiring test, real-database check, docs, gate |
> | 3 (autosaves and docs) | 11-14 | autosave and restore sanitization, `AutosaveService.AutosavesOf`, `GET`/`POST` autosave routes, wiring test, docs, gate |
>
> Merge order is PR 1, PR 2, PR 3. PR 2 uses `content.CanEditPostRow` from PR 1; PR 3 uses the revision mapper and parent resolver from PR 2. Each branches from `main` after the previous one merges. All three use M24 PR 1's REST helpers; if M24 PR 1 has not merged when PR 1 starts, do task 1.0.
>
> **Open questions come first.** `requirements.md` lists eleven open questions, each with a default. Before starting a task that a question affects, ask the owner and record the answer in this file's Notes. The tasks below implement the defaults. Questions that change a task: 1 (none if "no"; if "yes", add a task after 3.2 to extend `RESTComment` and honor `?context=edit` on the `GET` handlers), 2 (task 12.2), 3 (task 2.2), 4 (task 3.2), 5 (tasks 7.2, 8.2), 8 (task 12.2), 9 (tasks 3.2, 8.2), 10 (tasks 2.2, 8.2).
>
> **Strict-TDD spine.** Every behavior-adding implementation task is preceded by the task that writes its failing test, run and seen to fail **for the stated reason** before the implementation starts. A test that fails only because a new symbol does not compile counts as RED. Documentation, capture, verification and gate tasks have no RED step and say so.
>
> **Storage handling.** PR 1 and PR 2 each touch storage. Each contract takes `storagetest.NewReposWithPrefixFunc`, reads the vendor and prefix it is given, and holds no literal prefix, vendor name or placeholder style. Each PR runs the whole storage suite against throwaway MySQL 8.0 and PostgreSQL 16 containers in its cross-vendor task (1.3, 6.3) and again in its final gate (4.2, 9.3).
>
> **Standing gate convention.** After every phase that ends a PR: `gofmt -l .` empty, and `go vet ./...`, `go build ./...`, `go test ./...` green. `TestBuiltinGolden` runs in every gate; a failure there is a stop, not an `-update`. None of this milestone's changes alters a golden-exercised response. When a gate step fails, fix what is visible, rerun the whole gate once, and record the result in the commit message.
>
> **Property tests** use `testing/quick` with a seeded generator, as `internal/sanitize` and M22 do. They sit inside the task that owns the behavior.
>
> **Capture tasks (3.1b, 8.1b, 12.1b).** These need a maintainer with a WordPress 6.x site and no secrets. They record the WordPress version, the request, and the redactions in `provenance.json` (the file M24's capture tasks create in `internal/web/testdata/wp/`; create it if M24 has not). They are not skipped silently: if no capture is possible when the PR is opened, the PR description says so and the tests rely on the tables in `design.md`.

## Tasks

## Phase 1 — Comment storage port (`internal/domain`, `internal/storage`, TDD) — PR 1

- [x] 1.0 Only if M24 PR 1 has not merged (no `internal/web/rest_context.go` on `main`): create `internal/web/rest_context.go` and `internal/web/rest_schema.go` with `restCtx`, `parseRESTContext`, `restAuthStatus`, `writeRESTDenied`, `filterRESTFields`, `restSchemaDef`, `restProp`, `filterRESTContext` exactly as `plans/24-rest-site-endpoints/design.md` specifies, with the tests of M24 task 1.1, and tell the M24 owner that M24 task 1.2 is done. Otherwise this task is a no-op; note "M24 helpers present" in the commit message. (No RED step beyond M24's test file.)
      Files: `internal/web/rest_context.go`, `internal/web/rest_schema.go`, `internal/web/rest_context_test.go`
      Verify: `go test ./internal/web -run 'TestParseRESTContext|TestRESTAuthStatus|TestFilterRESTFields|TestFilterRESTContext'` passes. _(Req 12.1)_
- [x] 1.1 Write the failing contract test first. New `internal/storage/storagetest/commentedit_contract.go` with `RunCommentEditorContract(t *testing.T, newRepos NewReposWithPrefixFunc)`, registered in `sqlite_test.go`, `mysql_test.go`, `postgres_test.go` as `TestSQLiteCommentEditorContract`, `TestMySQLCommentEditorContract`, `TestPostgresCommentEditorContract` (copy the skip pattern of `TestMySQLPostDependentsPurgerContract`). Seed through SQL with the given prefix, using `bun`-free `database/sql` and the vendor's placeholder style the way `postdependents_contract.go` does: post P with comments A (top level), B (reply to A), C (reply to B), D (reply to B), E (unrelated, with commentmeta `k=v`), and commentmeta rows on B (`_wp_trash_meta_status`, `x`). Subtests: (1) `Update` of A writes `comment_author`, `comment_author_email`, `comment_author_url`, `comment_author_IP`, `comment_content`, `comment_agent`, `comment_parent`, `user_id`, `comment_post_ID`, `comment_date` and `comment_date_gmt`, leaves `comment_approved` as it was, and leaves every other row byte-identical; (2) `Update` with a changed `comment_approved` field on the struct does not change the column; (3) `Update` of ID 99999 returns `domain.ErrNotFound`; (4) `Update` that writes identical values succeeds on MySQL (affected rows 0 is not an error); (5) `Delete(B)` re-points C and D to A, removes B's commentmeta rows only, removes B, leaves E and E's meta, A's meta; (6) `Delete(A)` of a top-level comment sets its replies' `comment_parent` to 0; (7) `Delete(99999)` returns `ErrNotFound` and deletes nothing; (8) a comment whose mixed-case columns hold `Ünï-code` and 4-byte text round-trips through `Update`. The harness must compile only after 1.2 adds `repos.CommentEditor`.
      Files: `internal/storage/storagetest/commentedit_contract.go`, `internal/storage/storagetest/sqlite_test.go`, `internal/storage/storagetest/mysql_test.go`, `internal/storage/storagetest/postgres_test.go`
      Verify: `go test ./internal/storage/storagetest -run CommentEditor` fails (compile: no port, no `CommentEditor` field). _(Req 6.1-6.5)_
- [x] 1.2 Implement the port and the storage. In `internal/domain/repository.go` add `CommentEditor` after `CommentWriter` (design "domain.CommentEditor"). In `internal/storage/wprepo/comments.go` add `CommentRepo.Update` (one `UPDATE`, `bun.Ident` columns, `formatTS` dates, `errNotFoundIfMissing` with an `Exists` probe) and `CommentRepo.Delete` (`RunInTx`: select `comment_parent`, re-point replies, delete commentmeta, delete comment; `sql.ErrNoRows` is `ErrNotFound`), and add `_ domain.CommentEditor = (*CommentRepo)(nil)` to the `var (...)` block. In `internal/storage/factory.go` add `CommentEditor domain.CommentEditor` to `Set`, assigned from the `comments` repo beside `CommentWriter`.
      Files: `internal/domain/repository.go`, `internal/storage/wprepo/comments.go`, `internal/storage/factory.go`
      Verify: `go test ./internal/storage/storagetest -run CommentEditor` passes on SQLite; `go build ./...`; `go test ./internal/storage/...` still passes. _(Req 6.1-6.4)_
- [x] 1.3 Cross-vendor verification, before wiring (no RED step). Start throwaway containers and run the whole storage suite with both DSN variables set, with no `CommentEditor` subtest skipped:
      `docker run -d --name g25-mysql -e MYSQL_ROOT_PASSWORD=grimoire_ci -e MYSQL_DATABASE=grimoire_test -p 3306:3306 mysql:8.0`;
      `docker run -d --name g25-pg -e POSTGRES_PASSWORD=grimoire_ci -e POSTGRES_USER=grimoire -e POSTGRES_DB=grimoire_test -p 5432:5432 postgres:16`;
      wait until both accept connections; then
      `GRIMOIRE_TEST_MYSQL_DSN='root:grimoire_ci@tcp(127.0.0.1:3306)/grimoire_test?parseTime=true&multiStatements=true' GRIMOIRE_TEST_POSTGRES_DSN='postgres://grimoire:grimoire_ci@127.0.0.1:5432/grimoire_test?sslmode=disable' go test ./internal/storage/... -count=1 -v`;
      then `docker rm -f g25-mysql g25-pg`. Fix any vendor difference in `comments.go` (for example identifier quoting of `comment_author_IP` on PostgreSQL) and rerun the whole command.
      Files: (verification only)
      Verify: the suite is green on SQLite, MySQL and PostgreSQL; `docker ps -a` shows no leftover container. _(Req 6.5)_

## Phase 2 — Comment service (`internal/content`, TDD) — PR 1

- [x] 2.1 Write the failing tests first. New `internal/content/postcaps_test.go`: `CanEditPostRow` and `CanDeletePostRow` over a matrix of principals (none, subscriber, contributor, author, editor, administrator, a custom-role principal holding `edit_products` and `edit_others_products`) and rows (`post`, `page`, registered type `product` with `capability_type: product`, an unmanaged type `shop_order`, own and others', `publish`, `private`, `draft`); and that the result equals `RevisionWriteService.authorizeParent`'s allow/deny for every cell (use `List` as the probe). New `internal/content/comments_update_test.go` with the service built on the real SQLite store (as `comments_test.go` does) plus `WithEditor`: (a) `Update` applies each patch field and leaves the rest; (b) a nil patch changes no column (P3); (c) content is sanitized with the actor's tier (`sanitize.Anonymous()` strips `<script>`; a principal with `unfiltered_html` keeps it); (d) content that sanitizes to empty is `ErrCommentEmpty` and writes nothing; (e) `Parent` rules: self, a descendant, a comment on another post, a missing comment, `0` (clears), a valid sibling; (f) `PostID` change to a missing post is `ErrCommentPostInvalid`; (g) byte limits at 245/246, 100/101, 200/201, 65525/65526 return `*CommentLengthError` with the right `Code`; (h) `Update` on a missing ID is `domain.ErrNotFound`; (i) without `WithEditor` it returns `ErrCommentEditorUnavailable`; (j) `SetStatus` table: `approved`, `approve`, `1`, `hold`, `0`, `spam`, `trash`, `unspam`, `untrash`, an unknown value, the same status twice, `trash` writes both `_wp_trash_meta_*` keys and `untrash` removes them; P2 (`testing/quick`): for every recognized value, `SetStatus` then `ByID` shows the requested status; (k) `Delete` returns the earlier row and removes the comment and meta; P1: deleting one comment leaves every other row unchanged except re-pointed `comment_parent`.
      Files: `internal/content/postcaps_test.go`, `internal/content/comments_update_test.go`
      Verify: `go test ./internal/content -run 'TestCanEditPostRow|TestCanDeletePostRow|TestCommentUpdate|TestCommentSetStatus|TestCommentDelete'` fails (compile: the symbols do not exist). _(Req 1, 2, 3, 4, 6)_
- [x] 2.2 Implement. New `internal/content/postcaps.go` with `CanEditPostRow` and `CanDeletePostRow`. In `internal/content/comments.go` add `CommentPatch`, `WithEditor`, a one-line `HasEditor`, `Update`, `Delete`, `SetStatus`, `ErrCommentEditorUnavailable`, `ErrCommentParentInvalid`, `ErrCommentPostInvalid`, `CommentLengthError` per design. Reuse `Approve`, `Unapprove`, `MarkSpam`, `NotSpam`, `Trash`, `Untrash`; add no status logic of their own. Apply Open question 3's default: `Update` never touches `AuthorIP` or `Agent` unless the patch sets them. Apply Open question 10's default: the parent cycle check from the design. `CommentService.Create`'s behavior must not change (`go test ./internal/content` still passes).
      Files: `internal/content/postcaps.go`, `internal/content/comments.go`
      Verify: the 2.1 command passes; `go test ./internal/content` passes. _(Req 1-4, 6)_

## Phase 3 — REST comment update and delete (`internal/web`, `cmd/grimoire`, TDD) — PR 1

- [x] 3.1 Write the failing handler tests first. New `internal/web/rest_comments_write_test.go` on `newAppPasswordRESTRouter` (it returns the seeded `*storage.Repositories`; extend its construction, in the test file only, so the comment service has `WithEditor(repos.CommentEditor)`). Cases: the capability matrix for `PUT` with anonymous (401 `rest_cannot_edit`), subscriber (403), author on a post they do not own (403), author on their own post (200), editor and administrator (200) and the same for `DELETE` (`rest_cannot_delete`); a missing comment is 404 `rest_comment_invalid_id` for an anonymous caller too (404 before 401); a comment whose post was deleted is 404 `rest_post_invalid_id`; `PUT`, `PATCH` and `POST` give identical results for the same body; a partial body changes only named fields; `content` as string and as `{"raw": ...}`; markup-only content is 400 `rest_comment_content_invalid`; a wrong-typed `parent` and `author_email` `"nope"` are one 400 `rest_invalid_param` `Invalid parameter(s): author_email, parent`; `author_ip` ignored for an author-role caller and stored for an editor; `author` rules (another user needs `moderate_comments`, absent user is 400 `rest_comment_author_invalid`, same user is a no-op and keeps the stored name); `type` other than `comment` is 404 `rest_comment_invalid_type`; `post` move to a missing post is 403 `rest_comment_invalid_post_id`, to a post the caller cannot edit is 401/403 `rest_cannot_edit`; `parent` rules (400 `rest_comment_invalid_parent`); each length code; `status` aliases and the status-only and unknown-status cases of Requirement 3; field edits plus `status` in one request apply both and a failed validation applies neither; the stored `comment_author_IP` and `comment_agent` survive an edit that does not supply them; the response has every key of Requirement 5.1 in order, `type` `comment`, `meta` `{}`, `content.raw` equal to the stored text, `_links` with `author` only for a user comment, `up` with `post_type`, `in-reply-to` only with a parent, all hrefs absolute; `_fields=id,status` keeps two keys; `context=view` on the write is ignored; `DELETE` without force trashes (200, status `trash`, `_wp_trash_meta_status` present), a second `DELETE` is 410 `rest_already_trashed`; `DELETE ?force=true` is 200 `{"deleted": true, "previous": {...}}`, re-parents replies, removes meta, and a following `GET` is 404; a session caller without `X-CSRF-Token` is 403 `rest_forbidden` and with it succeeds, an Application Password caller needs none; the `rest.response` filter sees the update body and the delete envelope; the collection `PUT`/`PATCH`/`DELETE /comments` still answer 501; existing GET tests are untouched. Replace `TestRESTCommentWriteMethods501` with a test of the collection stub (and the stub on `/comments/{id}` when the service has no editor).
      Files: `internal/web/rest_comments_write_test.go`, `internal/web/rest_apppassword_comments_test.go`
      Verify: `go test ./internal/web -run 'TestRESTCommentUpdate|TestRESTCommentDelete|TestRESTCommentWriteStub'` fails with 501 on the `/comments/{id}` routes. _(Req 1-5, 12.2)_
- [x] 3.1b Capture WordPress output for the golden files (no RED step; a capture task). On a WordPress 6.x site, with an administrator Application Password and a throwaway comment with one reply, request `POST /wp-json/wp/v2/comments/{id}` with `{"content":"x","author_name":"n","status":"hold"}`, `DELETE /comments/{id}` (trash), `DELETE /comments/{id}?force=true`, and `GET /comments/{id}?context=edit`. Redact the site URL to `https://example.test`, IDs to stable values, IPs to `203.0.113.1`. Save to `internal/web/testdata/wp/comment_edit.json`, `comment_trash.json`, `comment_delete_force.json` and add entries to `provenance.json` (`wordpress_version`, `captured_at`, `requests`, `redactions`). Record in this task's note: the key order of the edit object, whether `author_avatar_urls` appears with default settings, the exact `link` shape, the `_links` keys and `embeddable` flags, and the length limits `wp_get_comment_fields_max_lengths` returns on that install. Differences from `design.md` go to the Notes section.
      Files: `internal/web/testdata/wp/*.json`
      Verify: files exist and `provenance.json` parses. _(Req 2.7, 5.1, 5.3; design "Risks")_
- [x] 3.2 Implement. In `internal/content/rest.go` add `RESTCommentContent`, `RESTCommentEdit`, `CommentEdit`. In `internal/web/rest_envelope.go` add `PostType string \`json:"post_type,omitempty"\`` to `restLink`. New `internal/web/rest_comments_write.go` with `registerRESTCommentWrites`, `handleRESTCommentUpdate`, `handleRESTCommentDelete`, `canEditComment`, `mapRESTCommentEdit`, the body decoding and per-field validation, `schemaComment`. In `registerRESTComments` (`rest_comments.go`) route `POST`/`PUT`/`PATCH`/`DELETE /comments/{id}` to the new handlers when `s.comments.HasEditor()`, else keep the stub; keep the collection stubs. Apply Open question 4's default (an unrecognized or unchanged `status` is ignored and the answer is 200) and Open question 9's default (`meta` ignored on write, `{}` in the response). Use `writeRESTDenied` and `filterRESTFields` from M24. Extend `restRoutes`/`restRouteIndex`: `/wp/v2/comments/(?P<id>[\d]+)` gets `GET`, `PUT`, `PATCH`, `POST`, `DELETE` (only `GET` when `s.comments` has no editor). Update `TestRESTIndex` and `TestRESTNamespaceIndex` for the new methods. Do not change `mapRESTComment`, `RESTComment` or `Comment`.
      Files: `internal/content/rest.go`, `internal/web/rest_envelope.go`, `internal/web/rest_comments_write.go`, `internal/web/rest_comments.go`, `internal/web/rest_router.go`, `internal/web/rest_router_test.go`
      Verify: the 3.1 command passes; `go test ./internal/web` passes (all existing comment read tests unmodified). _(Req 1-5, 12.1)_
- [x] 3.3 Write the failing wiring test first. New `cmd/grimoire/assembly_rest_comments_test.go` (style of `assembly_trash_test.go`): `TestBuildHandlerRESTCommentWrite` drives `buildHandler` on SQLite with an Application Password, `PUT /wp-json/wp/v2/comments/{id}` answers 200 and the stored content changed, `DELETE ...?force=true` answers 200 and the row is gone.
      Files: `cmd/grimoire/assembly_rest_comments_test.go`
      Verify: `go test ./cmd/grimoire -run TestBuildHandlerRESTCommentWrite` fails with 501. _(Req 12.2)_
- [x] 3.4 Wire. In `cmd/grimoire/assembly.go` change line 66 to `comments := content.NewCommentService(...).WithEditor(repos.CommentEditor)`.
      Files: `cmd/grimoire/assembly.go`
      Verify: the 3.3 command passes; `go test ./cmd/grimoire` passes including `TestBuiltinGolden` with no `-update`. _(Req 12.2, 12.4)_

## Phase 4 — Documentation and final gate for PR 1

- [x] 4.1 Final documentation for PR 1 (no RED step). `docs/compatibility.md`: replace the "REST comments" gap sentence's `501` claim; add "M25 — REST comment write (PR 1)" in the style of the M22 and M23 entries: the routes and methods, the capability rule (`moderate_comments` or edit permission on the parent post, so an author can edit comments on their own posts, unlike the admin API), the writable fields, the status aliases, trash versus `force`, the re-parenting, the edit-context shape, the "Known gaps" list (no `author_avatar_urls`, no `children` link, no `meta`, `type` always `comment`, `comment_count` not maintained, reads unchanged and without `author`/`type`/`meta`/`context`), and the deviations (parent validation, IP and user agent preserved, `501` on the collection). Root `README.md`: the "REST comments" bullet becomes "update and delete exist; see compatibility". `plans/README.md`: M25 row "📝 Planned (PR 1 of 3 shipped)". `plans/wordpress-core-parity-roadmap/remaining-work.md`: Tier 1 item 2 marked closed by M25 PR 1. Check every relative link in the changed docs with the repo's link check and fix any broken link.
      Files: `docs/compatibility.md`, `README.md`, `plans/README.md`, `plans/wordpress-core-parity-roadmap/remaining-work.md`
      Verify: link check reports 0 broken. _(Req 12.5)_
- [x] 4.2 Final gate for PR 1, with cross-vendor verification. Confirm no new file under `internal/storage/migrations`; `go.mod` and `go.sum` unchanged; `git diff main -- internal/domain/repository.go` adds exactly `CommentEditor`; no new `GRIMOIRE_TEST_*` variable. Run `gofmt -l .` (empty), `go vet ./...`, `go build ./...`, `go test ./...`, `go test -count=2 ./...`, `go test -race ./internal/web ./internal/content ./internal/storage/... ./cmd/grimoire`. Cross-vendor: fresh throwaway containers (the 1.3 commands), the whole storage suite with both variables set, no `CommentEditor` subtest skipped, final lines in the PR description, containers removed. `TestBuiltinGolden` green with no `-update`.
      Files: (verification only)
      Verify: all green; results recorded in the PR description. _(Req 6.5, 12.4)_

## Phase 5 — Checkpoint

- [ ] 5. Checkpoint — Ensure all tests pass, ask the user if questions arise. Confirm the owner's answers to Open questions 1, 3 and 4 before PR 2 starts (PR 1 shipped their defaults).

## Phase 6 — Revision storage (`internal/domain`, `internal/storage`, TDD) — PR 2

- [x] 6.1 Write the failing contract test first. New `internal/storage/storagetest/revisionbrowse_contract.go` with `RunRevisionBrowserContract(t *testing.T, newRepos NewReposWithPrefixFunc)`, registered in the three vendor test files. Seed through the writer ports and SQL: parents P and Q; three revisions of P created with `CreateRevision` at distinct times; autosaves of P by authors 7 and 8 (`CreateRevision(..., true)`); one revision of Q; a child page of P (`post_parent = P`, `post_type = 'page'`); postmeta rows on one revision of P. Subtests: (1) `ListRevisionPosts(P, false)` returns the three revisions newest first with title, content, excerpt, `Slug`, `Author`, `Date`, `Modified`, `ParentID` and `Type = "revision"`, and neither autosave nor Q's revision nor the child page; (2) `ListRevisionPosts(P, true)` also returns both autosaves; (3) `AutosavesOf(P)` returns exactly the two autosave rows, any author; (4) `AutosavesOf` of a parent with none is an empty slice, not an error; (5) `DeleteRevision(P, id)` removes that row and its postmeta, leaves the other rows and Q's revision; (6) `DeleteRevision(P, childPageID)` returns `ErrNotFound` and deletes nothing; (7) `DeleteRevision(Q, idOfPRevision)` returns `ErrNotFound`; (8) `DeleteRevision` of a missing ID returns `ErrNotFound`; (9) deleting an autosave row succeeds.
      Files: `internal/storage/storagetest/revisionbrowse_contract.go`, `internal/storage/storagetest/sqlite_test.go`, `internal/storage/storagetest/mysql_test.go`, `internal/storage/storagetest/postgres_test.go`
      Verify: `go test ./internal/storage/storagetest -run RevisionBrowser` fails (compile: no port, no `RevisionBrowser` field). _(Req 7.3, 8.4, 9.5)_
- [x] 6.2 Implement the port and the storage. In `internal/domain/repository.go` add `RevisionBrowser` after `RevisionWriter`. In `internal/storage/wprepo/revisions.go` add `PostRepo.ListRevisionPosts`, `AutosavesOf`, `DeleteRevision` (design "domain.RevisionBrowser"), reusing `autosaveNamePrefix` and the `postColumns`/`toDomainPosts` helpers; add `_ domain.RevisionBrowser = (*PostRepo)(nil)` to the compile-time block. In `internal/storage/factory.go` add `RevisionBrowser domain.RevisionBrowser` to `Set`, assigned from the `PostRepo` that provides `Revisions`.
      Files: `internal/domain/repository.go`, `internal/storage/wprepo/revisions.go`, `internal/storage/factory.go`
      Verify: `go test ./internal/storage/storagetest -run RevisionBrowser` passes on SQLite; `go build ./...`. _(Req 7.3, 8.4, 9.5)_
- [x] 6.3 Cross-vendor verification, before wiring (no RED step). Same commands as 1.3 with container names `g25-mysql` and `g25-pg`, no `RevisionBrowser` subtest skipped. Fix any vendor difference in `revisions.go` and rerun the whole command.
      Files: (verification only)
      Verify: the suite is green on SQLite, MySQL and PostgreSQL; no leftover container. _(Req 7.3)_

## Phase 7 — Revision service and the ownership fix (`internal/content`, TDD) — PR 2

- [x] 7.1 Write the failing tests first. In `internal/content/revisions_test.go` (new tests; extend `fakeRevisionWriter` only if needed for existing tests, and give the new tests a fake that also implements `RevisionBrowser`): (a) `Get` and `Restore` with the ID of a child page whose `ParentID` equals the parent return `domain.ErrNotFound` and `Restore` writes nothing (this case fails today, which is the point); (b) `Get` of a real revision still works; (c) `ListPosts` returns full rows for an editor and `ErrNotFound` for a caller who cannot edit the parent, with and without autosaves; (d) `Delete` allows an editor, returns `ErrForbidden` for a caller who can edit but not delete the parent (a contributor-level cap set: `edit_posts` without `delete_posts` on an own draft), `ErrNotFound` for a revision of another parent or a non-revision row; (e) `Delete` of an autosave row; (f) a service built without `WithRevisionBrowser` returns an error that the REST layer maps to 501 (`ErrRevisionBrowserUnavailable`).
      Files: `internal/content/revisions_test.go`
      Verify: `go test ./internal/content -run 'TestRevision'` fails: case (a) returns the child page today, and the other cases fail to compile. _(Req 9.4, 9.5, 7.3)_
- [x] 7.2 Implement. In `internal/content/revisions.go` add `WithRevisionBrowser`, `ListPosts`, `Delete`, `ErrRevisionBrowserUnavailable`, and the `rev.Type != "revision"` rejection in `revisionOf`. Apply Open question 5's default: the REST layer passes `includeAutosaves=false`; the service method exposes the flag. In `cmd/grimoire/assembly.go` pass `content.WithRevisionBrowser(repos.RevisionBrowser)` to `NewRevisionWriteService`. The admin API routes need no change.
      Files: `internal/content/revisions.go`, `cmd/grimoire/assembly.go`
      Verify: the 7.1 command passes; `go test ./internal/content ./internal/web -run 'Revision|Autosave'` passes (admin revision tests unchanged). _(Req 9.4, 9.5)_

## Phase 8 — REST revisions (`internal/web`, `cmd/grimoire`, TDD) — PR 2

- [ ] 8.1 Write the failing handler tests first. New `internal/web/rest_revisions_test.go` using a server with the real SQLite store, a registry with one hierarchical registered type (`handbook`, `capability_type: handbook`), `WithAdminRevisions` and `WithRESTRevisions`. Cases for `posts`, `pages` and `handbook`: the list is empty before an edit and has one entry after a `PUT` of the post; ordering (date desc, `order=asc`, `orderby=id`, `orderby=slug`, `orderby=title`, `orderby=include` with and without `include`, `orderby=relevance` with and without `search`); `include`, `exclude`, `offset`, `search`; `per_page` clamped to `rest.per_page_max`; no `per_page` returns all and `X-WP-TotalPages` is 1; empty list `X-WP-TotalPages: 0`; `page=99` returns `[]`; wrong-type parent (a page ID on `/posts/{id}/revisions`) is 404 `rest_post_invalid_parent`; a missing parent is 404 before 401; anonymous 401 and subscriber 403 `rest_cannot_read`; an author on someone else's post is 403; an author on their own draft is 200; a registered type with `capability_type` is gated by that family (an author without `edit_handbooks` is 403); `GET .../revisions/{id}` returns the full shape (Requirement 9.1) in `view` and `edit` (`raw` only in edit), `embed` returns only the embed keys, `context=bogus` is 400 `rest_invalid_param`, `_fields=id,slug`; a child page ID is 404 `rest_post_invalid_id`; a revision of another parent is 404 `rest_revision_parent_id_mismatch`; an autosave ID is readable; a zero `post_date_gmt` prints `null`; `_links` has only `parent`; `DELETE` without `force` is 501 `rest_trash_not_supported` and deletes nothing; `DELETE ?force=true` as an editor is 200 `{"deleted": true, "previous": {...edit shape...}}` and the row and its postmeta are gone; a contributor who can edit but not delete the parent gets 403 `rest_cannot_delete`; CSRF rules; `POST`/`PUT`/`PATCH` on the item answer 501; deleting a post removes its revisions (existing behavior, one assertion); the `rest.response` filter sees the list and the delete envelope; routes are absent (404 `rest_no_route`) when `WithRESTRevisions` was not called.
      Files: `internal/web/rest_revisions_test.go`
      Verify: `go test ./internal/web -run 'TestRESTRevisions'` fails with 404 `rest_no_route` on the new paths. _(Req 7, 8, 9, 12)_
- [ ] 8.1b Capture WordPress output for the golden files (no RED step; a capture task). On a WordPress 6.x site, edit a post twice, then request `GET /posts/{id}/revisions?context=view`, `?context=edit`, `GET /posts/{id}/revisions/{rev}?context=edit`, and `DELETE /posts/{id}/revisions/{rev}?force=true`. Redact as in 3.1b. Save `revision_view.json`, `revision_edit.json`, `revision_delete.json` beside the comment files and extend `provenance.json`. Record: the revision `guid` value, the `date` source (the parent's `post_modified` or the save time), `excerpt.rendered` trailing whitespace for empty and non-empty excerpts, whether autosave rows appear in `/revisions` (settles Open question 5's premise), the `X-WP-Total` headers, and the `_links` keys.
      Files: `internal/web/testdata/wp/*.json`
      Verify: files exist and `provenance.json` parses. _(Req 7.3, 9.1; design "Risks")_
- [ ] 8.2 Implement. In `internal/content/rest.go` add `RESTRevisionText`, `RESTRevision` and `RESTMapper.Revision`. New `internal/web/rest_revisions.go` with `restRevisionService`, `WithRESTRevisions`, `registerRESTRevisions`, `restRevisionParent`, the three handlers, `parseRESTRevisionQuery`, `mapRESTRevision` and `schemaRevision`. Call `s.registerRESTRevisions(nr)` from `registerREST` after `registerRESTCustomPosts`. Add the route patterns to `restRouteIndex` per base only when `s.restRevisions != nil` (`/wp/v2/{base}/(?P<parent>[\d]+)/revisions` `GET`, and `.../revisions/(?P<id>[\d]+)` `GET`, `DELETE`). Apply Open question 5's default (autosave rows excluded from the list), Open question 9's default (`meta` is `{}`) and Open question 10's defaults (ownership check on delete, empty array for `page` beyond the last). Extend `TestRESTIndex` and `TestRESTNamespaceIndex`.
      Files: `internal/content/rest.go`, `internal/web/rest_revisions.go`, `internal/web/rest_router.go`, `internal/web/rest_router_test.go`
      Verify: the 8.1 command passes; `go test ./internal/web ./internal/content` passes. _(Req 7, 8, 9, 12.1)_
- [ ] 8.3 Write the failing wiring test first. New `cmd/grimoire/assembly_rest_revisions_test.go`: `TestBuildHandlerRESTRevisions` drives `buildHandler`, updates a post twice over REST, `GET /wp-json/wp/v2/posts/{id}/revisions` lists two entries, `DELETE ...?force=true` removes one.
      Files: `cmd/grimoire/assembly_rest_revisions_test.go`
      Verify: `go test ./cmd/grimoire -run TestBuildHandlerRESTRevisions` fails with 404. _(Req 12.2)_
- [ ] 8.4 Wire. In `cmd/grimoire/assembly.go` add `.WithRESTRevisions(revisionWrite, nil)` after `.WithAdminRevisions(revisionWrite, autosave)`.
      Files: `cmd/grimoire/assembly.go`
      Verify: the 8.3 command passes; `go test ./cmd/grimoire` including `TestBuiltinGolden` with no `-update`. _(Req 12.2, 12.4)_

## Phase 9 — Real-data check, documentation and final gate for PR 2

- [ ] 9.1 Real-database check (no RED step). New `test/e2e/m25_realdb_test.go` per design "Testing Strategy": `TestM25RealDBE2E` skips without `GRIMOIRE_TEST_WP_DSN`, validates `GRIMOIRE_TEST_WP_PREFIX` like `m22_trash_realdb_test.go`, reads comments (mapping each with `content.CommentEdit`) and revisions and autosaves of up to 200 parents (mapping each with `RESTMapper.Revision`), requires no error and no panic, and logs counts of zero dates, unknown `comment_approved` values and empty `guid`s. Read-only. Run it once against a copy of a real WordPress database if one is available, and record the counts in the PR description; otherwise record that it skipped.
      Files: `test/e2e/m25_realdb_test.go`
      Verify: `go vet ./test/e2e`; `go test ./test/e2e -run TestM25RealDBE2E` skips or passes. _(Req 9.1; design "Risks")_
- [ ] 9.2 Final documentation for PR 2 (no RED step). `docs/compatibility.md`: "M25 — REST revisions (PR 2)" with the routes per base, the capability rule, the list parameters, the shape in each context, `501` without `force`, the ownership-check fix and its effect on the admin API (`404` for a non-revision row), the deviations (autosave rows excluded from the list, `[]` for a page beyond the last, no `Link` headers, ownership checked on delete), and "Known gaps" (no `meta`, no `_embed`, no `OPTIONS`). `plans/README.md`: M25 row "(PR 2 of 3 shipped)". `remaining-work.md`: Tier 1 item 3 note. Check relative links with the repo's link check.
      Files: `docs/compatibility.md`, `plans/README.md`, `plans/wordpress-core-parity-roadmap/remaining-work.md`
      Verify: link check reports 0 broken. _(Req 12.5)_
- [ ] 9.3 Final gate for PR 2, with cross-vendor verification. Confirm no new file under `internal/storage/migrations`; `go.mod` and `go.sum` unchanged; `git diff main -- internal/domain/repository.go` adds exactly `RevisionBrowser` (on top of PR 1's `CommentEditor` if both are merged). Run the 4.2 command list, with `-race` over the same packages. Cross-vendor: fresh containers (the 6.3 commands), no `RevisionBrowser` subtest skipped, containers removed. `TestBuiltinGolden` green with no `-update`.
      Files: (verification only)
      Verify: all green; results recorded in the PR description. _(Req 9.5, 12.4)_

## Phase 10 — Checkpoint

- [ ] 10. Checkpoint — Ensure all tests pass, ask the user if questions arise. Confirm the owner's answers to Open questions 2, 5 and 8 before PR 3 starts.

## Phase 11 — Autosave and restore sanitization (`internal/content`, TDD) — PR 3

- [ ] 11.1 Write the failing tests first. In `internal/content/autosave_test.go` and `revisions_test.go`: (a) an autosave by a caller without `unfiltered_html` with `<script>alert(1)</script><em>x</em>` in content and `<b>t</b>` in title stores `<em>x</em>` and `t` (the fake writer records what reached it); (b) a caller with `unfiltered_html` stores the content byte-identical; (c) a title that sanitizes to empty is stored empty and `Save` succeeds; (d) a service built without `WithAutosavePolicy` still sanitizes (default policy); (e) `Restore` by a caller without `unfiltered_html` of a revision holding `<script>` writes the stripped content onto the parent and the pre-restore snapshot is unchanged; (f) a policy error aborts `Restore` before `posts.Update`; (g) `Snapshot` is unchanged. Add an admin-API assertion in `internal/web/adminapi_autosave_test.go` that the admin autosave route now stores sanitized content.
      Files: `internal/content/autosave_test.go`, `internal/content/revisions_test.go`, `internal/web/adminapi_autosave_test.go`
      Verify: `go test ./internal/content ./internal/web -run 'Autosave|Restore'` fails (the markup is stored unsanitized today; the option symbols do not exist). _(Req 11)_
- [ ] 11.2 Implement. In `internal/content/autosave.go` add `WithAutosavePolicy` and the `policy` field (default `sanitize.New()`); in `internal/content/revisions.go` add `WithRevisionPolicy`, the field, and the shared `sanitizeRevisionFields`; call it in `Save` and `Restore`. In `cmd/grimoire/assembly.go` pass `content.WithAutosavePolicy(contentPolicy)` and `content.WithRevisionPolicy(contentPolicy)`.
      Files: `internal/content/autosave.go`, `internal/content/revisions.go`, `cmd/grimoire/assembly.go`
      Verify: the 11.1 command passes; `go test ./internal/content ./internal/web ./cmd/grimoire` passes. _(Req 11)_

## Phase 12 — REST autosaves (`internal/web`, `cmd/grimoire`, TDD) — PR 3

- [ ] 12.1 Write the failing handler tests first. New `internal/web/rest_autosaves_test.go`, same harness as 8.1 plus `WithRESTRevisions(revisionWrite, autosave)`. Cases for `posts`, `pages`, `handbook`: `GET .../autosaves` is `[]` with no autosave; `POST` creates one, answers 200 (not 201) with the revision shape in `edit` context (`content.raw` present) and a second `POST` by the same caller overwrites the same row (`id` unchanged, one row in the database) while a `POST` by another editor adds a second row, and the list then has two entries; `POST` changes neither `post_content`, `post_modified` nor `post_status` of the parent, also when the parent is the caller's own draft (Open question 2's default; assert it); `POST` with `title` as `{"raw": "t"}`; other post fields in the body are ignored; a wrong-typed `content` is 400 `rest_invalid_param`; sanitized content (Requirement 11) through the REST route; `POST` anonymous 401 `rest_cannot_edit`, subscriber 403, author on another's post 403; `{id}` missing or `0` is 404 `rest_post_invalid_id`; a page ID on `/posts/{id}/autosaves` is 404 `rest_post_invalid_parent`; `GET .../autosaves/{aid}` returns the row, `404 rest_post_no_autosave` for a missing ID, a normal revision's ID and another parent's autosave; `GET` permission is `rest_cannot_read` ("view autosaves"); `PUT`/`PATCH`/`DELETE` answer 501; CSRF rules; `rest.response` sees every success body; the routes are absent when `WithRESTRevisions` got no autosave service.
      Files: `internal/web/rest_autosaves_test.go`
      Verify: `go test ./internal/web -run 'TestRESTAutosaves'` fails with 404 `rest_no_route`. _(Req 10, 12)_
- [ ] 12.1b Capture WordPress output for the golden files (no RED step; a capture task). On a WordPress 6.x site, as an editor on another author's published post, `POST /posts/{id}/autosaves` with `{"title":"t","content":"c","excerpt":"e"}`, then `GET /posts/{id}/autosaves` and `GET /posts/{id}/autosaves/{aid}`. Save `autosave_edit.json` and extend `provenance.json`. Record the key set (including `preview_link`), the status code, and the autosave `slug`.
      Files: `internal/web/testdata/wp/*.json`
      Verify: files exist and `provenance.json` parses. _(Req 10.4; design "Risks")_
- [ ] 12.2 Implement. In `internal/content/autosave.go` add `WithAutosaveBrowser` and `AutosaveService.AutosavesOf`. New `internal/web/rest_autosaves.go` with `restAutosaveService`, `registerRESTAutosaves`, the three handlers and the body decoding of Requirement 10.4. `registerREST` calls `registerRESTAutosaves` after `registerRESTRevisions`; the routes register only when `s.restAutosaves != nil`. Apply Open question 2's default (`POST` writes only the autosave row) and Open question 8's default (`preview_link` omitted). Add the autosave route patterns to `restRouteIndex` only when `s.restAutosaves != nil`. Extend the index tests. Do not touch `cmd/grimoire` yet.
      Files: `internal/content/autosave.go`, `internal/web/rest_autosaves.go`, `internal/web/rest_router.go`, `internal/web/rest_router_test.go`
      Verify: the 12.1 command passes when the test builds its server with `WithRESTRevisions(revisionWrite, autosave)`; `go test ./internal/web ./internal/content` passes. _(Req 10, 12.1)_
- [ ] 12.3 Write the failing wiring test first. In `cmd/grimoire/assembly_rest_revisions_test.go` add `TestBuildHandlerRESTAutosaves`: `POST /wp-json/wp/v2/posts/{id}/autosaves` with an Application Password answers 200, the stored autosave holds the sanitized content, and the parent's `post_content` is unchanged.
      Files: `cmd/grimoire/assembly_rest_revisions_test.go`
      Verify: `go test ./cmd/grimoire -run TestBuildHandlerRESTAutosaves` fails with 404. _(Req 10, 11, 12.2)_
- [ ] 12.4 Wire. In `cmd/grimoire/assembly.go` pass `content.WithAutosaveBrowser(repos.RevisionBrowser)` to `NewAutosaveService` and change the 8.4 call to `.WithRESTRevisions(revisionWrite, autosave)`.
      Files: `cmd/grimoire/assembly.go`
      Verify: the 12.3 command passes; `go test ./cmd/grimoire` including `TestBuiltinGolden` with no `-update`. _(Req 12.2, 12.4)_

## Phase 13 — Documentation and final gate for PR 3

- [ ] 13.1 Final documentation for PR 3 (no RED step). `docs/compatibility.md`: "M25 — REST autosaves (PR 3)" with the routes, the all-authors list, the `200` on create, the sanitization of autosave and restore (and that the admin API gained it), the deviations (parent never updated by an autosave, `preview_link` omitted), and an updated "Known gaps". The "Revisions and autosave" entry of the M18 section is left as is and cross-linked. Root `README.md`: one sentence naming the revision and autosave routes. If M24 PR 3 has merged, add the M25 routes to `docs/rest-parity.md`. `plans/README.md`: M25 row "✅ Implemented (3 of 3 shipped)". `remaining-work.md`: Tier 1 items 2 and 3, the REST media `DELETE` row (unchanged, noted), the `OPTIONS` row (M25 adds none). `docs/user-guide.md` is not refreshed here (stale for other reasons, per the roadmap note). Check relative links with the repo's link check.
      Files: `docs/compatibility.md`, `README.md`, `docs/rest-parity.md` (if present), `plans/README.md`, `plans/wordpress-core-parity-roadmap/remaining-work.md`
      Verify: link check reports 0 broken. _(Req 12.5, 12.6)_
- [ ] 13.2 Final gate for PR 3. Confirm no new file under `internal/storage/migrations`; `go.mod` and `go.sum` unchanged; `git diff main -- internal/domain` is empty for this PR. Run `gofmt -l .` (empty), `go vet ./...`, `go build ./...`, `go test ./...`, `go test -count=2 ./...`, `go test -race ./internal/web ./internal/content ./cmd/grimoire`. `TestBuiltinGolden` green with no `-update`. Run `TestM25RealDBE2E` again if a real database is available.
      Files: (verification only)
      Verify: all green; results recorded in the PR description. _(Req 11, 12.4)_

## Phase 14 — Checkpoint

- [ ] 14. Checkpoint — Ensure all tests pass, ask the user if questions arise. Confirm whether the owner wants any deviation in Open question 10 changed to WordPress's behavior; each is a separate small follow-up.

## Notes

- No sub-task is optional. The two contract tests, the property tests (P1-P3), the wiring tests, the capture tasks, the cross-vendor runs and the `TestBuiltinGolden` check are this milestone's done-definition.
- **TDD exceptions are explicit:** 1.0, 1.3, 3.1b, 4.1, 4.2, 6.3, 8.1b, 9.1, 9.2, 9.3, 12.1b, 13.1, 13.2 (setup, capture, documentation, verification, gate).
- **Wiring is tested where it is wired.** 3.3/3.4 (`TestBuildHandlerRESTCommentWrite`), 8.3/8.4 (`TestBuildHandlerRESTRevisions`) and 12.3/12.4 (`TestBuildHandlerRESTAutosaves`) pair one added line with the named test.
- **No golden file in `cmd/grimoire/testdata` changes.** `TestBuiltinGolden` staying green with no `-update` is evidence that no existing response changed.
- **Property tests:** P1-P3 live in 2.1; each carries a `// Feature: rest-comment-write-and-revisions, Property N: …` tag and runs at least 100 iterations with a fixed seed.
- **Task 3.1b capture (WordPress 6.9.4, 2026-12-04, throwaway containers, provenance in `internal/web/testdata/wp/provenance.json`).** Differences from `design.md`: (1) `author_avatar_urls` is present with default settings (sizes 24, 48, 96); grimoire omits it (no avatars, M37). (2) `meta` is `{"_wp_note_status": null}` in 6.9.4, not `{}`; grimoire sends `{}` (Open question 9). (3) `content.rendered` is `wpautop` output. (4) `_links` carries `self` (with `targetHints.allow`), `collection`, `up` (embeddable, `post_type`), `children` (embeddable, `?parent={id}`); `author` only for a user comment, `in-reply-to` only for a reply. (5) The `previous` object of a forced delete has no `_links`. (6) Key order is the schema order (`id, post, parent, author, author_name, author_email, author_url, author_ip, author_user_agent, date, date_gmt, content, link, status, type, author_avatar_urls, meta, _links`); grimoire's `map[string]any` bodies print alphabetically, like every other REST body. (7) `link` is the post permalink plus `#comment-{id}`; grimoire keeps `/?p={post}#comment-{id}`. (8) `wp_get_comment_fields_max_lengths()` returns 245, 100, 200, 65525, as designed. (9) A forced delete of a parent set the reply's `comment_parent` to the deleted comment's own parent. (10) A second `DELETE` without `force` answers `410 rest_already_trashed`. `schemaComment` (design "schema table") was not added: nothing reads it until `OPTIONS` exists (tracked below).
- **Answers to open questions** are recorded here when received (none yet).
- **Known divergences kept on purpose** (each in `docs/compatibility.md`): comment `parent` is validated; author IP and user agent are preserved on update; a revision delete checks ownership; autosave rows are not in the revision list; an autosave never updates the parent draft; a `page` beyond the last returns `[]`; no `Link` headers; `type` is always `comment`; `preview_link` and `author_avatar_urls` are omitted; the collection `PUT`/`PATCH`/`DELETE /comments` answer `501`.
- **Not done here (tracked):** `OPTIONS` on the M25 routes; `context` and the missing fields on the existing comment reads; `meta`; `children` links and `_embed`; `posts.comment_count`; comment types `note` and `reaction`; avatars (M37); the REST media `DELETE` without `force` fix; `/batch/v1`.

## Task Dependency Graph

```json
{
  "waves": [
    { "id": 0, "tasks": ["1.0", "1.1"] },
    { "id": 1, "tasks": ["1.2"] },
    { "id": 2, "tasks": ["1.3", "2.1"] },
    { "id": 3, "tasks": ["2.2"] },
    { "id": 4, "tasks": ["3.1", "3.1b"] },
    { "id": 5, "tasks": ["3.2"] },
    { "id": 6, "tasks": ["3.3"] },
    { "id": 7, "tasks": ["3.4"] },
    { "id": 8, "tasks": ["4.1"] },
    { "id": 9, "tasks": ["4.2"] },
    { "id": 10, "tasks": ["5"] },
    { "id": 11, "tasks": ["6.1"] },
    { "id": 12, "tasks": ["6.2"] },
    { "id": 13, "tasks": ["6.3", "7.1"] },
    { "id": 14, "tasks": ["7.2"] },
    { "id": 15, "tasks": ["8.1", "8.1b"] },
    { "id": 16, "tasks": ["8.2"] },
    { "id": 17, "tasks": ["8.3"] },
    { "id": 18, "tasks": ["8.4"] },
    { "id": 19, "tasks": ["9.1", "9.2"] },
    { "id": 20, "tasks": ["9.3"] },
    { "id": 21, "tasks": ["10"] },
    { "id": 22, "tasks": ["11.1"] },
    { "id": 23, "tasks": ["11.2"] },
    { "id": 24, "tasks": ["12.1", "12.1b"] },
    { "id": 25, "tasks": ["12.2"] },
    { "id": 26, "tasks": ["12.3"] },
    { "id": 27, "tasks": ["12.4"] },
    { "id": 28, "tasks": ["13.1"] },
    { "id": 29, "tasks": ["13.2"] },
    { "id": 30, "tasks": ["14"] }
  ]
}
```
