# Requirements Document

M25 — REST comment write, revisions and autosaves

## Introduction

> **Status: 📝 Planned (outline depth).** Written against `main` at `db4f34b` (M23 shipped). It needs a refinement pass before implementation, in the same way the roadmap's M9 and M10 did.

Replace the `501` stubs on `PUT`/`PATCH`/`DELETE /comments/{id}` with real handlers, and add `/posts/{id}/revisions` and `/posts/{id}/autosaves` (and the page equivalents) to REST.

**Size:** M. **Source:** `plans/wordpress-core-parity-roadmap/remaining-work.md`, Tier 1 items 2 and 3. **Depends on:** None. Reuses the admin-API logic in `adminapi_comments.go` and `adminapi_revisions.go`.

**The gap.** `internal/web/rest_comments.go` lines 54-57 route comment update and delete to `restNotImplemented`. Revisions and autosave work only through `/admin/api`; no `/revisions` or `/autosaves` route is registered in `rest_router.go`.

**Verified against the code at that commit.**

- Revision and autosave services already enforce `capability_type` for registered types (M18), so the REST layer can reuse them without new gates.
- Collection-level `DELETE` still answers `501`; WordPress does the same, so it stays.

## Requirements

### Requirement 1

**User story:** As a moderator, I want to update and delete a comment over REST, so that integrations can moderate.

#### Acceptance criteria

1. WHEN an authorized caller sends `PUT`, `PATCH` or `POST /comments/{id}`, THEN the system SHALL update `content`, `status`, `author_name`, `author_email`, `author_url` and `parent` through the existing comment service, sanitized by the M10a policy.
2. WHEN a caller sends `DELETE /comments/{id}` without `force`, THEN the system SHALL move the comment to trash (`comment_approved = 'trash'`) and return the comment; with `force=true` the system SHALL delete the row, its `commentmeta`, and re-parent its replies as WordPress does.
3. IF the caller lacks `moderate_comments` and is not the author with `edit_comment`, THEN the system SHALL return `403 rest_cannot_edit`.

### Requirement 2

**User story:** As an editor client, I want `/posts/{id}/revisions`, so that I can list, read and delete revisions.

#### Acceptance criteria

1. WHEN a client requests `/posts/{id}/revisions`, THEN the system SHALL list `post_type = 'revision'` children of that post in the WordPress item shape, gated on `edit_post` for the parent.
2. WHEN a caller sends `DELETE /posts/{id}/revisions/{rev}?force=true`, THEN the system SHALL delete that revision; without `force` the system SHALL answer `501`, as WordPress does.

### Requirement 3

**User story:** As an editor client, I want `/posts/{id}/autosaves`, so that a client can save a draft without publishing.

#### Acceptance criteria

1. WHEN a client sends `POST /posts/{id}/autosaves`, THEN the system SHALL store the autosave through the existing autosave service and return it in the WordPress item shape.
2. WHEN a client requests `GET /posts/{id}/autosaves`, THEN the system SHALL return the caller's autosave for that post.

## Out of scope

- The admin Comment Trash view (M37).
- `/batch`, which needs its own design (M24 follow-up if wanted).

## Open questions

- Should the REST `/batch/v1` endpoint ship here? It is not on the Tier 1 list; the default is no.
