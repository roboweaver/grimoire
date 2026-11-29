# M26 — Front-end search, template hierarchy, password protection and sticky posts: Design

## Overview

Serve `/?s=`, add the missing WordPress template candidates (`single-{type}`, `page-{slug}`, `front-page`, `home`, `404`, `search`, `category-{slug}`, `_wp_page_template`), gate password-protected posts, and float sticky posts on the home page.

**Size:** M. **Dependencies:** M24 if the keyword query is built there (otherwise this milestone builds it).

## Approach

- Extend the `hierarchy` map in `internal/render/engine.go` to a candidate-list resolver; keep a single resolution path as the M9a decision requires.
- `_wp_page_template` is read from postmeta; the value names a file in the active theme.
- Search uses the keyword filter from M24, adds `search` to the router, and registers `search` as a reserved path only if `/search/term` is wanted (WordPress serves `/search/term` too; decide in the first task).
- Password check: the cookie format is `wp-postpass_` plus the COOKIEHASH and a phpass hash of the password. Record the exact cookie name and hash in the design before coding.

## Testing strategy

- Handler, service and contract tests follow the existing patterns in the packages named above. Storage changes run the cross-vendor suite on SQLite, and on throwaway MySQL 8.0 and PostgreSQL 16 containers before merge.
- Behavior that mirrors WordPress is checked against captured, privacy-redacted WordPress output, not against memory of WordPress.
- Documentation (`docs/compatibility.md`, README, this folder's parent roadmap) is updated in the same pull request as the behavior it describes.

## Constraints

- No PHP, no cgo, no new dependency unless the design above names it and the task list records the decision.
- Every storage change is additive: no destructive schema change to a WordPress-owned table.
- Write paths pass content through the M10a policy and honor the capability model.
