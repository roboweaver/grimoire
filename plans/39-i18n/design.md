# M39 — Internationalization and localization: Design

## Overview

Load `.mo` translation files and honor the `WPLANG` option for core strings in the admin, default theme and REST error messages.

**Size:** M. **Dependencies:** None.

## Approach

- A pure-Go `.mo` reader (the format is small) in `internal/i18n`; no cgo, no new dependency.
- Admin strings need extraction from the React app into message catalogs; propose `react-intl` or a minimal hook and decide in design.
- Plural forms are evaluated from the `Plural-Forms` header; test with languages that have more than two forms.

## Testing strategy

- Handler, service and contract tests follow the existing patterns in the packages named above. Storage changes run the cross-vendor suite on SQLite, and on throwaway MySQL 8.0 and PostgreSQL 16 containers before merge.
- Behavior that mirrors WordPress is checked against captured, privacy-redacted WordPress output, not against memory of WordPress.
- Documentation (`docs/compatibility.md`, README, this folder's parent roadmap) is updated in the same pull request as the behavior it describes.

## Constraints

- No PHP, no cgo, no new dependency unless the design above names it and the task list records the decision.
- Every storage change is additive: no destructive schema change to a WordPress-owned table.
- Write paths pass content through the M10a policy and honor the capability model.
