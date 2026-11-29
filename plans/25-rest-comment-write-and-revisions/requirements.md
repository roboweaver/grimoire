# Requirements Document

M25 — REST comment write, revisions and autosaves

## Introduction

> **Status: 📝 Planned (full depth).** Written against `main` at `e358142` (M23 shipped, plan roadmap merged in #101). Read the code and the WordPress core source (trunk) listed under "Evidence" before changing any answer below. Items that need an owner decision are under "Open questions". Each has a default, and the tasks implement the defaults.

Off-the-shelf REST clients (the WordPress mobile apps, Gutenberg's revisions panel, moderation tools, `wp-api` libraries) update and delete comments, list and delete post revisions, and save autosaves over `wp/v2`. grimoire answers `501` for the comment writes and has no revision or autosave route in `wp-json`. The same operations exist in `/admin/api` for the Spectrum admin. This milestone serves them over REST with WordPress's field sets, capability rules and error codes, reusing the admin services where they exist and adding the storage they lack.

**Size:** M. **Source:** `plans/wordpress-core-parity-roadmap/remaining-work.md`, Tier 1 items 2 and 3. **Depends on:** nothing for correctness. It reuses the REST helpers that M24 PR 1 adds (`parseRESTContext`, `restAuthStatus`, `writeRESTDenied`, `filterRESTFields`, `restSchemaDef`, `filterRESTContext`); see "Merge order" in `design.md`.

**Compatibility target** (owner decision, recorded in the roadmap): data and API clients keep working. Nothing here executes PHP.

M25 ships as three pull requests, each a working increment:

- **PR 1, comment update and delete:** `PUT`, `PATCH` and `POST /comments/{id}`, `DELETE /comments/{id}`, the edit-context comment shape, one additive storage port (`domain.CommentEditor`) with a three-vendor contract test. Requirements 1-6.
- **PR 2, revisions:** `GET /{posts,pages,<rest_base>}/{id}/revisions`, `GET .../revisions/{rev}`, `DELETE .../revisions/{rev}?force=true`, one additive storage port (`domain.RevisionBrowser`) with a three-vendor contract test, and a fix to the revision ownership check. Requirements 7-9.
- **PR 3, autosaves and docs:** `GET` and `POST /{posts,pages,<rest_base>}/{id}/autosaves`, `GET .../autosaves/{id}`, sanitization of autosave and restore content, the compatibility docs. Requirements 10-12.

## Corrections to the outline, from the code and WordPress core

The outline this file replaces was written before the code was read for this plan. These items change it.

| # | Outline said | Code and WordPress core |
|---|---|---|
| 1 | Update needs `moderate_comments`, or the author with `edit_comment`. | grimoire has no `edit_comment` capability and no comment-author concept for writes (`internal/auth/roles.go` grants `moderate_comments` to editor and administrator only). In WordPress, `check_edit_permission` allows a caller who holds `moderate_comments` **or** `edit_comment`, and `edit_comment` is a meta capability that maps to `edit_post` on the comment's parent post, not to authorship of the comment. M25 implements the same rule with `auth.CanEditPostSuffix` on the parent post. An author can therefore edit comments on their own posts. See Requirement 1. |
| 2 | "update `content`, `status`, `author_name`, `author_email`, `author_url` and `parent`." | WordPress's update arguments are `author`, `author_email`, `author_ip`, `author_name`, `author_url`, `author_user_agent`, `content`, `date`, `date_gmt`, `parent`, `post`, `status`, `meta`. `type` is read-only and a differing `type` answers `404 rest_comment_invalid_type`. M25 implements all of them except `meta` (Requirement 2, Open question 9). |
| 3 | `DELETE` "move the comment to trash (`comment_approved = 'trash'`) and return the comment". | Correct, with two additions. A comment already in the trash answers `410 rest_already_trashed`. A forced delete answers `200` with `{"deleted": true, "previous": <edit-context comment>}`, not the comment. The trash representation already exists: `content.CommentService.Trash` writes `_wp_trash_meta_status` and `_wp_trash_meta_time` commentmeta. |
| 4 | Forced delete "re-parent[s] its replies as WordPress does". | Confirmed from `wp_delete_comment`: replies get the deleted comment's own `comment_parent`, and the comment's `commentmeta` rows are deleted. No storage method does either today (`domain.CommentWriter` has only `Create` and `UpdateStatus`; `CommentMetaRepository.Delete` removes one key). New port needed (Requirement 6). |
| 5 | Collection `PUT`/`PATCH`/`DELETE /comments` stay `501` "as WordPress does". | WordPress has no handler for those methods on the collection and answers `404 rest_no_route`. grimoire answers `501 rest_cannot_edit` today (`registerRESTComments`). M25 leaves it unchanged: the `501` is existing behavior that no client depends on, and changing it is outside this milestone. |
| 6 | `GET /posts/{id}/autosaves` "return[s] the caller's autosave". | WordPress returns **every** autosave row of the post, one per author (`get_items` filters `post_name` by `{id}-autosave`). The single-item route `GET /posts/{parent}/autosaves/{id}` and the collection both exist. M25 returns all authors' autosave rows to a caller who can edit the post, as WordPress does. |
| 7 | "An autosave never changes the parent's `post_content`." | True of grimoire's `AutosaveService.Save`. It is **not** true of WordPress: when the post is a `draft` or `auto-draft` authored by the caller and no post lock is held by someone else, `create_item` updates the post itself. M25 keeps grimoire's rule (Open question 2). |
| 8 | Parents are `post`, `page` and "registered custom types that support revisions". | `RevisionWriteService` and `AutosaveService` accept any type for which `content.WritableType` is true: `post`, `page` and every registered type. The registry has no `supports` list, and M24 derives `revisions` for every registered type. `attachment` is not writable through these services and gets no revision route (WordPress does not register one either). |
| 9 | "non-revision-capable types answer `404`." | The route does not exist for them. A parent of the wrong type for the route (a page ID on `/posts/{id}/revisions`) answers `404 rest_post_invalid_parent`, the WordPress code. |
| 10 | "Revision and autosave services already enforce `capability_type` for registered types (M18), so the REST layer can reuse them without new gates." | Correct for the write gate, but the services collapse "forbidden" into `domain.ErrNotFound` on purpose (admin API leak rule). WordPress answers `401`/`403` `rest_cannot_read`. The REST handlers therefore check the capability themselves before calling the service (Requirement 7.2). |
| 11 | No finding. | `RevisionWriteService.revisionOf` accepts any `posts` row whose `post_parent` equals the URL's parent, without checking `post_type = 'revision'`. A child page or an attachment of the parent is returned by `Get` and applied by `Restore`. M25 fixes it in PR 2 (Requirement 9.4). |
| 12 | No finding. | `AutosaveService.Save` and `RevisionWriteService.Restore` write title, content and excerpt without the M10a policy. A caller without `unfiltered_html` can store markup that tier B would strip, by saving an autosave and restoring it. M25 closes it in PR 3 (Requirement 11). |
| 13 | No finding. | The existing REST comment body (`content.RESTComment`) has no `author`, `author_email`, `author_ip`, `author_user_agent`, `type` or `content.raw`, and `GET /comments` ignores `?context`. The write responses need those fields (WordPress returns the edit context for them). See Requirement 5 and Open question 1. |
| 14 | No finding. | The `comments` table that grimoire creates (`internal/storage/migrations/*/0003_comments_media_menus.up.sql`) has no `comment_type` and no `comment_karma` column. Imported WordPress tables have both. `type` is therefore always `comment` in M25 responses and neither column is read or written. |
| 15 | No finding. | `OPTIONS` handling does not exist (`grep` for `MethodOptions` and `Access-Control` in `internal/web` finds nothing). M24 PR 3 adds it for M24's routes only. M25 adds none (Open question 7). |

## Evidence

WordPress core (trunk, `wordpress-develop`), read for this plan:

- `src/wp-includes/rest-api/endpoints/class-wp-rest-comments-controller.php`: `update_item_permissions_check`, `update_item`, `delete_item_permissions_check`, `delete_item`, `prepare_item_for_database`, `prepare_item_for_response`, `prepare_links`, `get_item_schema`, `handle_status_param`, `check_edit_permission`, `get_comment`.
- `src/wp-includes/rest-api/endpoints/class-wp-rest-revisions-controller.php`, `class-wp-rest-autosaves-controller.php`.
- `src/wp-includes/comment.php`: `wp_update_comment`, `wp_delete_comment`, `wp_trash_comment`, `wp_check_comment_data_max_lengths`.
- REST handbook pages: Comments, Post Revisions, Page Revisions, Autosaves (developer.wordpress.org/rest-api/reference/).

Trunk also contains comment types `note` and `reaction`. They are out of scope (see "Out of scope"); the text below describes the plain `comment` type.

Not verified: no running WordPress was queried. Exact JSON bodies (key order, `guid` for revision rows, the length limits in Requirement 2.7) come from reading code, so PR 1 and PR 2 each include a capture task before their golden files are final.

## Glossary

- **Edit context**: the WordPress REST `context=edit` view of a resource. Comment writes always answer in it.
- **Parent**: the `posts` row a revision or autosave belongs to (`post_parent`).
- **Revision row**: a `posts` row with `post_type = 'revision'`, `post_status = 'inherit'`, named `{parent}-revision-vN`.
- **Autosave row**: a revision row named `{parent}-autosave-v1`, one per (parent, author).
- **Auth status**: `401` when the request has no principal, `403` when it has one (`rest_authorization_required_code()`).
- **Edit permission (comment)**: the caller has a principal and either holds `moderate_comments` or can edit the comment's parent post.

## Requirements

### Requirement 1: Updating a comment follows WordPress's capability and error rules

**User story:** As a moderator or integration, I want to update a comment over REST, so that I do not need the admin to change it.

#### Acceptance criteria

1. WHEN a caller sends `PUT`, `PATCH` or `POST` to `/wp-json/wp/v2/comments/{id}`, THEN the system SHALL update the comment and answer `200` with the edit-context comment (Requirement 5). `POST` on `/comments/{id}` currently answers `501` and SHALL become an update, as in WordPress.
2. WHEN `{id}` is not a positive integer or no such comment exists, THEN the system SHALL answer `404 rest_comment_invalid_id` ("Invalid comment ID."), before any authorization check, for anonymous and authenticated callers alike. WHEN the comment's post no longer exists, THEN the system SHALL answer `404 rest_post_invalid_id` ("Invalid post ID.").
3. WHEN the caller lacks edit permission, THEN the system SHALL answer `rest_cannot_edit` ("Sorry, you are not allowed to edit this comment.") with the auth status.
4. WHEN the request sets `author` to a user ID other than the comment's current `user_id` and other than the caller's own ID, and the caller lacks `moderate_comments`, THEN the system SHALL answer `rest_comment_invalid_author` ("Sorry, you are not allowed to edit 'author' for comments.") with the auth status. WHEN the user does not exist, THEN `400 rest_comment_author_invalid` ("Invalid comment author ID."). WHEN `author` equals the comment's current `user_id`, THEN the system SHALL ignore it (no copy of the user's name, email and URL onto the comment).
5. WHEN the request sets `post` to a different post, THEN the system SHALL require that the post exists (else `403 rest_comment_invalid_post_id`, "Invalid post ID.") and that the caller can edit it (else `rest_cannot_edit` with the auth status).
6. WHEN the request sets `type` to anything other than `comment`, THEN the system SHALL answer `404 rest_comment_invalid_type` ("Sorry, you are not allowed to change the comment type.").
7. A session-authenticated request SHALL pass the CSRF check (`requireSessionCSRFREST`); a request authenticated with an Application Password SHALL skip it. The pattern is that of `handleRESTCommentCreate`.

### Requirement 2: Updatable fields, validation and sanitization

**User story:** As an API client, I want the same writable fields and validation as WordPress, so that my client library works unchanged.

#### Acceptance criteria

1. The system SHALL accept `author`, `author_email`, `author_ip`, `author_name`, `author_url`, `author_user_agent`, `content`, `date`, `date_gmt`, `parent`, `post` and `status`. A field absent from the body SHALL be left unchanged. `PUT`, `PATCH` and `POST` behave identically (partial update), as in WordPress.
2. WHEN `content` is a string, or an object with a string `raw`, THEN the system SHALL trim it, sanitize it with `sanitize.CommentContent` for the writing principal (`sanitize.For(principal)`), and store the result. WHEN the sanitized content is empty, THEN the system SHALL answer `400 rest_comment_content_invalid` ("Invalid comment content.") and write nothing.
3. WHEN a body value has the wrong JSON type (for example `parent` a string, `status` an object), THEN the system SHALL answer `400 rest_invalid_param` with message `Invalid parameter(s): <names>`, listing every offending name in schema order, and write nothing. `parent` and `post` must be integers `>= 0`. `author_email` must be empty or a valid email address. `author_url` must be empty or an absolute URL. `author_ip` must be empty or an IP address.
4. WHEN `author_ip` is supplied, THEN the system SHALL store it only if the caller holds `moderate_comments`. For any other caller the value SHALL be ignored.
5. WHEN `date` is supplied, THEN the system SHALL store it as `comment_date` and `comment_date_gmt` (grimoire has no per-site timezone, so local and GMT are equal). WHEN only `date_gmt` is supplied, the same. The accepted layout is the one `parseRESTPostWrite` uses for posts (`restWriteDateLayout`, `2006-01-02T15:04:05`). An unparsable value is `400 rest_invalid_param`.
6. WHEN `parent` is a positive ID, THEN the system SHALL require a comment with that ID on the same post that is not the comment itself and not a descendant of it, else `400 rest_comment_invalid_parent` ("Invalid comment parent ID."). WordPress does not check this for plain comments; the check keeps `comment_parent` from forming a loop (Open question 10 records it as a deviation).
7. WHEN a stored column limit would be exceeded, THEN the system SHALL answer `400` with the WordPress code and the message "Comment field exceeds maximum length allowed.": `comment_author_column_length` (author name over 245 bytes), `comment_author_email_column_length` (over 100), `comment_author_url_column_length` (over 200), `comment_content_column_length` (over 65525).
8. The system SHALL NOT overwrite the stored `comment_author_IP` or `comment_agent` unless the body supplies them (Open question 3). `author_user_agent` is stored as given after `sanitize_text_field`-equivalent cleaning (tags stripped, whitespace collapsed).
9. `author_name` SHALL be reduced to plain text the same way (`sanitize_text_field`).

### Requirement 3: Status changes through `status`

**User story:** As a moderator, I want `status` in the update body to approve, hold, spam or trash a comment, so that one request does both edits and moderation.

#### Acceptance criteria

1. The system SHALL accept `status` values `approved`, `approve`, `1` (approve), `hold`, `0` (hold), `spam`, `unspam` (hold), `trash`, `untrash`, using the existing `CommentService` methods `Approve`, `Unapprove`, `MarkSpam`, `NotSpam`, `Trash` and `Untrash`. `trash` writes `_wp_trash_meta_status` and `_wp_trash_meta_time`; `untrash` restores the previous status and removes both keys.
2. WHEN `status` equals the comment's current status, or is not one of the values above, THEN the system SHALL leave the status unchanged. When the request carries other fields, they are still applied and the answer is `200`. This is WordPress's behavior: it ignores the result of `handle_status_param` (Open question 4 covers the status-only case).
3. WHEN `status` is the only field and is not a recognized value, THEN the system SHALL answer `200` with the unchanged comment (Open question 4).
4. The system SHALL apply field edits first and the status change second, as WordPress does, so that a failed field validation never leaves a half-applied status change. Validation of every field SHALL complete before the first write.
5. The status in the response SHALL use the REST vocabulary of `restCommentStatus`: `hold`, `approved`, `spam`, `trash`; any other stored value (for example `post-trashed`) is printed as stored.

### Requirement 4: Deleting a comment

**User story:** As a moderator or integration, I want `DELETE /comments/{id}` to trash or permanently delete a comment, so that REST clients can clean up.

#### Acceptance criteria

1. WHEN a caller sends `DELETE /wp-json/wp/v2/comments/{id}` without `force`, THEN the system SHALL trash the comment through `CommentService.Trash` and answer `200` with the edit-context comment in status `trash`.
2. WHEN the comment is already in status `trash`, THEN the system SHALL answer `410 rest_already_trashed` ("The comment has already been trashed.") and change nothing.
3. WHEN the request has `force=true` (or `1`, per `restForceDelete`), THEN the system SHALL permanently delete the comment and answer `200` with `{"deleted": true, "previous": <edit-context comment as it was before deletion>}`. The delete SHALL, in one transaction, set `comment_parent` of every reply to the deleted comment's own `comment_parent`, delete the comment's `commentmeta` rows, and delete the `comments` row.
4. The `404`, authorization and CSRF rules are those of Requirement 1 with the codes `rest_comment_invalid_id`, `rest_cannot_delete` ("Sorry, you are not allowed to delete this comment.", auth status) and `rest_post_invalid_id`. A comment that disappears between the check and the write answers `500 rest_cannot_delete` ("The comment cannot be deleted.").
5. Comment trash is always supported. WordPress answers `501 rest_trash_not_supported` when `EMPTY_TRASH_DAYS` is 0; grimoire's comment trash does not depend on `content.trash_days` (the admin API trashes comments regardless), so no `501` path exists here (Open question 6 records the `comment_count` gap that goes with it).
6. Deleting SHALL NOT touch `posts.comment_count`, which no existing comment write maintains (Open question 6).

### Requirement 5: The edit-context comment shape and its links

**User story:** As an API client, I want the comment returned by a write to carry every field WordPress sends, so that my model stays in sync.

#### Acceptance criteria

1. The write responses (`PUT`/`PATCH`/`POST`, the trashing `DELETE`, and `previous` of a forced `DELETE`) SHALL contain: `id`, `post`, `parent`, `author` (the user ID, `0` for a guest), `author_name`, `author_email`, `author_url`, `author_ip`, `author_user_agent`, `date`, `date_gmt`, `content` (`{"rendered", "raw"}`), `link`, `status`, `type` (always `comment`), `meta` (always `{}`; Open question 9), then `_links`. `author_avatar_urls` SHALL be omitted: grimoire has no avatar support (M37), and WordPress omits the property when avatars are disabled.
2. `content.rendered` SHALL keep the existing rule of `content.Comment` (HTML-escaped stored text); `content.raw` SHALL be the stored text.
3. `_links` SHALL carry `self`, `collection`, `author` (embeddable, only when `user_id != 0`), `up` (embeddable, `post_type` set to the parent's type, only when the post exists) and `in-reply-to` (embeddable, only when `parent != 0`). `children` SHALL be omitted: `domain.CommentFilter` has no parent filter, so the link would need a new query. All hrefs are absolute through `restAbs`.
4. The write response SHALL go through `writeRESTResponse`, so a `rest.response` filter sees the same `map[string]any` shape that `mapRESTComment` produces for reads. `rest.pre_dispatch` fires for the new routes through `restPreDispatch`, which already wraps `/wp/v2`.
5. The existing `GET /comments` and `GET /comments/{id}` bodies SHALL NOT change (Open question 1). `TestRESTCommentSingleVisibleToModerator` and the other existing read tests stay green unmodified.
6. `?context=` on a write route SHALL be ignored (WordPress forces `edit`). `?_fields=` SHALL be honored with `filterRESTFields` (from M24), because WordPress honors it on every response.

### Requirement 6: Comment storage is additive, atomic and portable

**User story:** As an operator, I want comment edits and deletes to behave identically on SQLite, MySQL and PostgreSQL, so that results do not depend on the database.

#### Acceptance criteria

1. The system SHALL add one write port, `domain.CommentEditor`, with `Update` and `Delete`, implemented by `wprepo.CommentRepo`. It SHALL NOT change a schema or add a migration, and SHALL NOT widen `domain.CommentWriter` (a fake of that interface exists in tests).
2. `Update` SHALL write exactly `comment_post_ID`, `comment_author`, `comment_author_email`, `comment_author_url`, `comment_author_IP`, `comment_date`, `comment_date_gmt`, `comment_content`, `comment_agent`, `comment_parent` and `user_id`, and SHALL NOT write `comment_approved` (status goes through `UpdateStatus`) or any column not named. It SHALL return `domain.ErrNotFound` for a missing ID.
3. `Delete` SHALL run in one transaction: re-parent replies, delete `commentmeta`, delete the comment. It SHALL return `domain.ErrNotFound` for a missing ID and delete nothing in that case. It SHALL NOT delete replies and SHALL NOT touch other comments' meta.
4. Identifiers SHALL go through `bun.Ident` so the mixed-case WordPress column names (`comment_ID`, `comment_post_ID`, `comment_author_IP`) are quoted on PostgreSQL. The contract test SHALL take `storagetest.NewReposWithPrefixFunc` and use the vendor and prefix it is given.
5. The contract test `RunCommentEditorContract` SHALL run on SQLite always, and on MySQL 8.0 and PostgreSQL 16 when `GRIMOIRE_TEST_MYSQL_DSN` and `GRIMOIRE_TEST_POSTGRES_DSN` are set, and SHALL be green on all three before the PR 1 merge.

### Requirement 7: Revision list and read

**User story:** As an editor client, I want `/posts/{id}/revisions`, so that I can list and read revisions.

#### Acceptance criteria

1. The system SHALL register, for each of `posts` (type `post`), `pages` (type `page`) and each registered type's `rest_base`: `GET /{base}/{parent}/revisions` and `GET /{base}/{parent}/revisions/{id}`. Routes are registered only when the revision service is wired (`WithAdminRevisions`), and appear in the index only then.
2. WHEN `{parent}` is not a positive integer, does not exist, or is not of the route's type, THEN the system SHALL answer `404 rest_post_invalid_parent` ("Invalid post parent ID."), before any authorization check. WHEN the caller cannot edit the parent (`auth.CanEditPostSuffix` with the parent's registered suffix, status and author), THEN the system SHALL answer `rest_cannot_read` ("Sorry, you are not allowed to view revisions of this post.") with the auth status.
3. The list SHALL contain the parent's non-autosave revision rows (Open question 5), ordered by `date` descending then `id` descending. It SHALL honor `context`, `page`, `per_page`, `offset`, `order` (`asc`/`desc`), `orderby` (`date`, `id`, `include`, `slug`, `title`), `include`, `exclude` and `search` (case-insensitive substring of title and content, in memory). With no `per_page` the system SHALL return every revision (WordPress removes the default). With `per_page` it SHALL clamp to `rest.per_page_max`. `orderby=include` without `include`, and `orderby=relevance`, SHALL answer `400 rest_orderby_include_missing_include` ("You need to define an include parameter to order by include.") and `400 rest_no_search_term_defined` ("You need to define a search term to order by relevance.") when `search` is empty; with `search` set, `relevance` is accepted and orders as `date`.
4. The response headers SHALL include `X-WP-Total` and `X-WP-TotalPages` (`0` when the list is empty, else `1` without `per_page`). A `page` beyond the last returns an empty array (grimoire's convention; WordPress answers `400 rest_revision_invalid_page_number`, Open question 10). No `Link` header is sent (no grimoire collection sends one).
5. `GET .../revisions/{id}` SHALL answer `404 rest_post_invalid_id` ("Invalid revision ID.") when no revision row with that ID exists, and `404 rest_revision_parent_id_mismatch` (`The revision does not belong to the specified parent with id of "{parent}"`) when it belongs to another parent. An autosave row is a valid revision ID here, as in WordPress.
6. WHEN the revisions service reports a zero-retention configuration (`maxPerPost == 0`), the list SHALL be empty. (grimoire wires `-1`, unlimited, so this is a unit-test case only.)

### Requirement 8: Revision delete

**User story:** As an editor client, I want to delete a revision, so that I can prune history.

#### Acceptance criteria

1. The system SHALL register `DELETE /{base}/{parent}/revisions/{id}`.
2. The order of checks SHALL be WordPress's: parent invalid `404 rest_post_invalid_parent`; caller cannot delete the parent (`auth.CanDeletePostSuffix` with the parent's suffix, status and author) `rest_cannot_delete` ("Sorry, you are not allowed to delete revisions of this post.", auth status); revision invalid `404 rest_post_invalid_id`; caller cannot read revisions of the parent (Requirement 7.2); revision belongs to another parent `404 rest_revision_parent_id_mismatch` (WordPress does not check this on delete; Open question 10).
3. WHEN `force` is not `true` or `1`, THEN the system SHALL answer `501 rest_trash_not_supported` ("Revisions do not support trashing. Set 'force=true' to delete.") and delete nothing.
4. WHEN `force=true`, THEN the system SHALL delete the revision row and its `postmeta` rows and answer `200` with `{"deleted": true, "previous": <edit-context revision>}`. Deleting an autosave row is allowed. A failed delete answers `500 rest_cannot_delete` ("The post cannot be deleted.").
5. Session CSRF and Application Password rules are those of Requirement 1.7.
6. Deleting a revision SHALL NOT change the parent row, the other revisions, or any `_wp_trash_meta_*` data.

### Requirement 9: The revision shape and the revision-service fixes

**User story:** As an editor client, I want revision objects in WordPress's shape, so that Gutenberg's history panel and library clients parse them.

#### Acceptance criteria

1. A revision SHALL contain, in `view` and `edit`: `author`, `date`, `date_gmt`, `id`, `modified`, `modified_gmt`, `parent`, `slug`, `guid` (`{"rendered"}`, plus `raw` in `edit`), `title`, `content`, `excerpt` (`{"rendered"}`, plus `raw` in `edit`); `meta` SHALL be `{}`. In `embed` it SHALL contain only `author`, `date`, `id`, `parent`, `slug`, `title`, `content`, `excerpt`. `_links` SHALL carry only `parent` (absolute, the parent's REST route), as WordPress does; there is no `self` or `collection`. A zero date prints `null`.
2. `title.rendered` SHALL be the stored title and `content.rendered` SHALL be the mapper's rendering of the stored content (block comments stripped, as for posts); `excerpt.rendered` SHALL be the stored excerpt wrapped in `<p>` (WordPress's `the_excerpt` filter runs `wpautop`), or `""` when the stored excerpt is empty. It SHALL NOT use `content.Excerpt`, which builds an automatic excerpt from the content; WordPress does not do that for a revision. The capture task fixes the exact trailing whitespace.
3. `context` SHALL be validated with `parseRESTContext` (allowed `view`, `embed`, `edit`); `_fields` SHALL be honored. A caller who can reach the route can edit the post, so `edit` needs no further gate.
4. `RevisionWriteService.revisionOf` SHALL reject any row whose `Type` is not `revision`, returning `domain.ErrNotFound`. This fixes `Get` and `Restore` for the admin API as well (a child page or attachment of the parent is no longer served or applied as a revision). A regression test SHALL pin the old behavior as a failing case first.
5. `RevisionWriteService.Delete(ctx, actor, parentID, revisionID)` SHALL exist, check `auth.CanDeletePostSuffix`, check ownership and type, and call the new `RevisionBrowser.DeleteRevision`. It SHALL return `content.ErrForbidden` for a caller who can edit but not delete, and `domain.ErrNotFound` for a revision that does not exist, is not a revision, or belongs to another parent.

### Requirement 10: Autosaves

**User story:** As an editor client, I want `/posts/{id}/autosaves`, so that a client can save a draft state without publishing.

#### Acceptance criteria

1. The system SHALL register, per base as in Requirement 7: `GET /{base}/{id}/autosaves`, `POST /{base}/{id}/autosaves`, and `GET /{base}/{parent}/autosaves/{id}`. Routes require the autosave service (`WithAdminRevisions`).
2. `GET .../autosaves` SHALL return every autosave row of the parent as revision-shaped objects (Requirement 9.1) plus `preview_link`'s absence (grimoire has no preview route; Open question 8), for a caller who can edit the parent. Invalid parent: `404 rest_post_invalid_parent`; forbidden: `rest_cannot_read` ("Sorry, you are not allowed to view autosaves of this post.", auth status). An empty list is `[]` with `200`.
3. `GET .../autosaves/{id}` SHALL answer `404 rest_post_no_autosave` ("There is no autosave revision for this post.") when the parent has no autosave and `404 rest_post_invalid_id` ("Invalid post parent ID.") for a non-positive parent. The permission check is the revision route's (Requirement 7.2). Without an author filter it returns the autosave row with that ID if it is an autosave row of the parent, else the same `404 rest_post_no_autosave`.
4. `POST .../autosaves` SHALL accept `title`, `content` and `excerpt` (each a string, or an object with a string `raw`) and ignore every other post field. It SHALL answer `200` (not `201`) with the saved autosave in `edit` context. Invalid parent: `404 rest_post_invalid_parent`; caller cannot edit the parent: `rest_cannot_edit` ("Sorry, you are not allowed to edit this post.", auth status). `POST` with an empty or missing `{id}` is `404 rest_post_invalid_id` ("Invalid item ID.").
5. WHEN the caller already has an autosave row for the parent, THEN `POST` SHALL overwrite that row in place (one row per parent and author). It SHALL NOT change the parent post's row, `post_modified`, status or any other column, and SHALL NOT create a regular revision. (Existing `AutosaveService.Save` behavior.)
6. Session CSRF and Application Password rules are those of Requirement 1.7.
7. WHEN the parent is `draft` and the caller is its author, `POST` still writes only the autosave row (Open question 2).

### Requirement 11: Autosave and restore pass through the write-boundary policy

**User story:** As a site owner, I want revision content to be sanitized like post content, so that an autosave cannot smuggle markup past the M10a policy.

#### Acceptance criteria

1. `AutosaveService.Save` SHALL sanitize `Title` (`sanitize.PostTitle`), `Content` (`sanitize.PostContent`) and `Excerpt` (`sanitize.PostExcerpt`) with the policy and `sanitize.For(actor)` before storing, through a new option `WithAutosavePolicy`. With no policy configured it SHALL default to `sanitize.New()`, as `PostWriteService` does (fail closed).
2. `RevisionWriteService.Restore` SHALL sanitize the three fields with the restoring principal before `posts.Update`, through a new option `WithRevisionPolicy`, same default. A policy error SHALL abort the restore with the error unchanged and write nothing.
3. A title that sanitizes to empty SHALL be stored empty for an autosave (WordPress autosaves may have no title) and SHALL NOT fail the autosave.
4. Rows stored before this change are not rewritten. A restore of an old unsanitized autosave is sanitized at restore time by Requirement 11.2.
5. The admin API autosave and restore routes SHALL gain the same behavior (they call the same services). The change SHALL be listed in `docs/compatibility.md`.

### Requirement 12: Wiring, index, hooks, configuration and documentation

**User story:** As an integrator, I want discovery to list the new routes and the docs to say what is covered.

#### Acceptance criteria

1. `restRoutes` and `restRouteIndex` SHALL list `/wp/v2/comments/(?P<id>[\d]+)` with `GET`, `PUT`, `PATCH`, `POST`, `DELETE`; and, per base, `/wp/v2/{base}/(?P<parent>[\d]+)/revisions` (`GET`), `/wp/v2/{base}/(?P<parent>[\d]+)/revisions/(?P<id>[\d]+)` (`GET`, `DELETE`), `/wp/v2/{base}/(?P<id>[\d]+)/autosaves` (`GET`, `POST`) and `/wp/v2/{base}/(?P<parent>[\d]+)/autosaves/(?P<id>[\d]+)` (`GET`). The revision and autosave entries appear only when the revision and autosave services are wired. `TestRESTIndex` and `TestRESTNamespaceIndex` SHALL assert them.
2. Every success body of the new routes SHALL pass through `writeRESTResponse` (the `rest.response` filter). A test in the style of `TestRESTResponseFilterFiresOnIndexAndAppPasswordRoutes` SHALL prove it for one route per group.
3. The system SHALL add no configuration key and no environment variable. Comment edit, revision and autosave routes have no switch.
4. The system SHALL change no response body that `TestBuiltinGolden` or any existing REST test pins, except `TestRESTCommentWriteMethods501`, which is replaced.
5. `docs/compatibility.md`, the root `README.md` REST section, `plans/README.md` and `plans/wordpress-core-parity-roadmap/remaining-work.md` SHALL be updated as each PR ships (status, the "REST comments" gap text, the new route list).
6. WHEN M24 PR 3 has shipped, `docs/rest-parity.md` SHALL gain the M25 routes in the same PR as M25 PR 3.

## Out of scope

- Comment types `note` and `reaction` and their capability rules (trunk only).
- `author_avatar_urls` and avatars (M37).
- `meta` writes on comments, revisions and autosaves (Open question 9).
- The admin comment Trash view (M37), comment purge by age, and `posts.comment_count` upkeep.
- `children` link on comments, and `_embed` on comment, revision and autosave responses.
- `preview_link` on autosaves (needs a preview route; Open question 8).
- `/batch/v1` (a separate design; not on the Tier 1 list).
- `OPTIONS` for the M25 routes, and `context` / `?context=edit` on the existing comment `GET` routes (Open questions 1 and 7).
- `GET /comments` filters beyond `post` and `status` (WordPress's `author`, `parent`, `search`, `after`, `before`, `orderby` and others).
- Revisions of `wp_template`, `wp_global_styles` and other block-theme types (M40).
- A configurable revision retention limit (`maxPerPost` stays `-1`).

## Open questions

1. **Bring the existing comment reads to the full schema?** `GET /comments` and `GET /comments/{id}` omit `author`, `type` and `meta`, and ignore `?context`. Adding them (additive keys) and honoring `?context=edit` for `moderate_comments` callers would make reads match writes. It changes bodies existing clients receive. Default in this plan: no; reads stay byte-identical and the gap is listed in `docs/compatibility.md`. (Related to M24 Open question 3.)
2. **Autosave of the author's own draft.** WordPress updates the draft post itself when its author autosaves and no other user holds the post lock. grimoire's autosave never writes the parent, and the admin editor relies on that. Default: keep grimoire's rule. A Gutenberg client will see the post unchanged after an autosave of its own draft, and must save explicitly.
3. **IP and user agent on update.** WordPress overwrites `comment_author_IP` with the editor's `REMOTE_ADDR` and `comment_agent` with the editor's `User-Agent` on every comment update that does not supply them. Default: preserve the stored values (Requirement 2.8). Choosing WordPress's behavior would destroy the original commenter's IP on every moderation edit.
4. **`status` that is not a recognized value, or equals the current one, as the only field.** WordPress's code path answers `200` in practice (the update always carries an IP). Default: `200` with the unchanged comment (Requirement 3.2-3.3). The alternative is `400 rest_invalid_param`.
5. **Do revision lists include autosave rows?** WordPress's `/revisions` includes them (`post_status = 'inherit'`, no exclusion), and each has `slug` `{parent}-autosave-v1`. `RevisionBrowser` can return either. Default: exclude, to match `ListRevisions` and the admin API; autosaves are reachable through `/autosaves`.
6. **`posts.comment_count`.** WordPress updates it on every comment status change and delete. grimoire's moderation (`CommentService.Approve` and the others) never has, and nothing reads the column. Default: M25 does not maintain it; a separate task would cover create, moderation and delete together.
7. **`OPTIONS` for the M25 routes.** M24 PR 3 adds `OPTIONS` for M24's routes. Default: none for M25. After M24 PR 3 it is one table per resource added to M24's `rest_options.go`.
8. **`preview_link` on autosaves.** Gutenberg reads it. grimoire has no preview route. Default: omit the property.
9. **`meta` on comments, revisions and autosaves.** `{}` is returned and writes are ignored. Comment meta has no registered-meta mechanism in grimoire. Default: as stated.
10. **Deviations kept on purpose** (each listed in `docs/compatibility.md`): comment `parent` is validated (WordPress does not); a revision delete checks that the revision belongs to the URL's parent (WordPress does not); `page` beyond the last returns `[]` (WordPress answers `400`); no `Link` headers; `type` is always `comment`; `author_ip` and `author_user_agent` are preserved on update. The owner may answer "match WordPress" for any of them.
11. **Media `DELETE` without `force`.** The roadmap says the fix (`400` to `501`) "can ride with M25". It changes a response that `rest_media_delete_test.go` pins. Default: not part of M25; it stays unscheduled.
