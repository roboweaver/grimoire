# M25 — REST comment write, revisions and autosaves: Design

## Overview

Replace the `501` stubs on `PUT`/`PATCH`/`DELETE /comments/{id}` with real handlers, and add `/posts/{id}/revisions` and `/posts/{id}/autosaves` (and the page equivalents) to REST.

**Size:** M. **Dependencies:** None. Reuses the admin-API logic in `adminapi_comments.go` and `adminapi_revisions.go`.

## Approach

- Comment handlers call the same service methods as `adminapi_comments.go`; extract a shared function only if the two handlers would otherwise duplicate more than the call.
- Revisions and autosaves become thin REST views over the M7 services. Parent routes cover `post`, `page` and registered custom types that support revisions.
- Trash for comments uses `comment_approved = 'trash'` and the `_wp_trash_meta_*` commentmeta rows WordPress writes (the M22 convention). The comment Trash view in the admin stays in M37.

## Testing strategy

- Handler, service and contract tests follow the existing patterns in the packages named above. Storage changes run the cross-vendor suite on SQLite, and on throwaway MySQL 8.0 and PostgreSQL 16 containers before merge.
- Behavior that mirrors WordPress is checked against captured, privacy-redacted WordPress output, not against memory of WordPress.
- Documentation (`docs/compatibility.md`, README, this folder's parent roadmap) is updated in the same pull request as the behavior it describes.

## Constraints

- No PHP, no cgo, no new dependency unless the design above names it and the task list records the decision.
- Every storage change is additive: no destructive schema change to a WordPress-owned table.
- Write paths pass content through the M10a policy and honor the capability model.
