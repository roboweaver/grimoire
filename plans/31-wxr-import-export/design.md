# M31 — WXR import and export: Design

## Overview

Add `grimoire-cli import` and `grimoire-cli export` for the WordPress eXtended RSS format, so a site can move without sharing a database.

**Size:** L. **Dependencies:** M30 (termmeta), M25 (comment fields) helpful; M29 not required.

## Approach

- `internal/wxr` with a streaming `encoding/xml` decoder, so large files do not load into memory.
- Import writes through the existing write services, not raw SQL, to reuse sanitization, slug uniqueness and term counts. Cost: slower than direct inserts; accept it.
- Run inside one transaction per post batch, with a resumable report. The command mutates a database grimoire may not own, so it follows M14's rule: dry-run first, explicit `-apply`, never automatic.
- Round-trip test: export a seeded site, import into an empty one, compare.

## Testing strategy

- Handler, service and contract tests follow the existing patterns in the packages named above. Storage changes run the cross-vendor suite on SQLite, and on throwaway MySQL 8.0 and PostgreSQL 16 containers before merge.
- Behavior that mirrors WordPress is checked against captured, privacy-redacted WordPress output, not against memory of WordPress.
- Documentation (`docs/compatibility.md`, README, this folder's parent roadmap) is updated in the same pull request as the behavior it describes.

## Constraints

- No PHP, no cgo, no new dependency unless the design above names it and the task list records the decision.
- Every storage change is additive: no destructive schema change to a WordPress-owned table.
- Write paths pass content through the M10a policy and honor the capability model.
