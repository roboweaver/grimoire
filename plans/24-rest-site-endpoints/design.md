# M24 — REST site and editor-boot endpoints: Design

## Overview

Add the read-mostly `wp/v2` endpoints that WordPress clients call on start-up: `types`, `taxonomies`, `statuses`, `settings` (GET and PUT) and `search`, and confirm `users/me`.

**Size:** M. **Dependencies:** None. Reads `internal/registry` and the options repository.

## Approach

- New files `rest_types.go`, `rest_statuses.go`, `rest_settings.go`, `rest_search.go` under `internal/web`, registered from `registerREST...` beside the existing groups and listed in the namespace index.
- `types` and `taxonomies` are views over `internal/registry`; they need no storage. `statuses` is a fixed table.
- `settings` needs one option read/write port with a per-key type and sanitizer table. `internal/php` already serializes values the options table stores. The allow-list lives in code, so unknown options cannot be read or written.
- `search` reuses the public list query with a keyword filter. Keyword matching on `post_title`, `post_excerpt`, `post_content` uses a vendor-neutral `LIKE` through the existing repository filters (as M8's admin `search` does). M26 reuses the same query for the front-end `/?s=`; build it once here or in M26, not twice.

## Testing strategy

- Handler, service and contract tests follow the existing patterns in the packages named above. Storage changes run the cross-vendor suite on SQLite, and on throwaway MySQL 8.0 and PostgreSQL 16 containers before merge.
- Behavior that mirrors WordPress is checked against captured, privacy-redacted WordPress output, not against memory of WordPress.
- Documentation (`docs/compatibility.md`, README, this folder's parent roadmap) is updated in the same pull request as the behavior it describes.

## Constraints

- No PHP, no cgo, no new dependency unless the design above names it and the task list records the decision.
- Every storage change is additive: no destructive schema change to a WordPress-owned table.
- Write paths pass content through the M10a policy and honor the capability model.
