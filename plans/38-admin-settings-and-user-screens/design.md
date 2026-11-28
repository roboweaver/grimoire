# M38 — Admin settings, users and profile screens: Design

## Overview

Add settings screens (General, Reading, Discussion, Permalinks, Media), user list and edit, profile, and taxonomy management to the Spectrum admin.

**Size:** L. **Dependencies:** M24 (settings endpoints), M35 (auth flows).

## Approach

- Each screen is a view under `web/admin/src/views` using the existing `api/client.ts` and Spectrum components, with Vitest tests as the existing views have.
- `theme.yaml` gains an optional `menus:` map of location to label. The render layer asks for each declared location instead of only `primary`.
- Large: split into two pull requests (settings and permalinks; users and terms), each a complete increment.

## Testing strategy

- Handler, service and contract tests follow the existing patterns in the packages named above. Storage changes run the cross-vendor suite on SQLite, and on throwaway MySQL 8.0 and PostgreSQL 16 containers before merge.
- Behavior that mirrors WordPress is checked against captured, privacy-redacted WordPress output, not against memory of WordPress.
- Documentation (`docs/compatibility.md`, README, this folder's parent roadmap) is updated in the same pull request as the behavior it describes.

## Constraints

- No PHP, no cgo, no new dependency unless the design above names it and the task list records the decision.
- Every storage change is additive: no destructive schema change to a WordPress-owned table.
- Write paths pass content through the M10a policy and honor the capability model.
