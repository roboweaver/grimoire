# M30 — termmeta, links and REST meta fields: Design

## Overview

Add the `termmeta` and `links` tables, a Go equivalent of `register_meta`, and `meta` fields in REST for posts, users, comments and terms.

**Size:** M. **Dependencies:** None. M31 depends on this.

## Approach

- Add `termmeta` and `links` to all three vendor migrations and the overlay, with the same contract-test treatment as M20's tables. Preflight must treat the new tables as optional for reading and required only if features that need them are enabled.
- Registration is config-driven (`content:` block) plus a Go API in `pkg/extensions`, matching how the registry works for types.
- `links` has no REST route in WordPress core (the Links Manager is a plugin since 3.5); read repository only, no admin UI.

## Testing strategy

- Handler, service and contract tests follow the existing patterns in the packages named above. Storage changes run the cross-vendor suite on SQLite, and on throwaway MySQL 8.0 and PostgreSQL 16 containers before merge.
- Behavior that mirrors WordPress is checked against captured, privacy-redacted WordPress output, not against memory of WordPress.
- Documentation (`docs/compatibility.md`, README, this folder's parent roadmap) is updated in the same pull request as the behavior it describes.

## Constraints

- No PHP, no cgo, no new dependency unless the design above names it and the task list records the decision.
- Every storage change is additive: no destructive schema change to a WordPress-owned table.
- Write paths pass content through the M10a policy and honor the capability model.
