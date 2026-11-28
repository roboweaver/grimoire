# M27 — Permalink tokens, query-string redirects and runtime reload: Design

## Overview

Support the remaining `permalink_structure` tokens (`%category%`, `%author%`, `%hour%`, `%minute%`, `%second%`), redirect `?p=ID` and `?page_id=ID` to the canonical URL, serve `?rest_route=`, support the hour/minute/second forms of `?m=`, and apply a changed `permalink_structure` without a restart.

**Size:** M. **Dependencies:** None.

## Approach

- Classifier changes are in `internal/routing` (`classify.go`, `routing.go`); `Canonical` stays the single URL builder.
- Runtime reload: hold the compiled structure behind an atomic pointer; reload on an interval and on `SIGHUP`. Decide the interval in the design (the M22/M23 scheduler cadence config is a model).
- `%category%` needs a primary-category lookup; WordPress uses the first term by `term_id` unless Yoast-style meta overrides it, which is out of scope.
- Real-database fixtures (`realdb_*_test.go`) must be extended for each new token.

## Testing strategy

- Handler, service and contract tests follow the existing patterns in the packages named above. Storage changes run the cross-vendor suite on SQLite, and on throwaway MySQL 8.0 and PostgreSQL 16 containers before merge.
- Behavior that mirrors WordPress is checked against captured, privacy-redacted WordPress output, not against memory of WordPress.
- Documentation (`docs/compatibility.md`, README, this folder's parent roadmap) is updated in the same pull request as the behavior it describes.

## Constraints

- No PHP, no cgo, no new dependency unless the design above names it and the task list records the decision.
- Every storage change is additive: no destructive schema change to a WordPress-owned table.
- Write paths pass content through the M10a policy and honor the capability model.
