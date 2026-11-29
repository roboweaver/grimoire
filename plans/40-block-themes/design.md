# M40 — Block themes, theme.json and full-site editing data: Design

## Overview

Read `theme.json`, `templates/*.html`, `parts/*.html` and patterns, and serve the `wp_template`, `wp_template_part`, `wp_global_styles` and `wp_navigation` types and REST endpoints.

**Size:** XL. **Dependencies:** M32 (blocks), M26 (template resolver), M24 (REST). Outline depth only.

## Approach

- This milestone is an outline. It is planned only after the project decides whether existing block themes are a goal (see the open decisions in the roadmap).
- `theme.json` to CSS is a large, versioned spec (schema v2 and v3); pin the supported versions in the design.
- A Go theme and a block theme must be able to coexist in one install; the engine picks by files present.

## Testing strategy

- Handler, service and contract tests follow the existing patterns in the packages named above. Storage changes run the cross-vendor suite on SQLite, and on throwaway MySQL 8.0 and PostgreSQL 16 containers before merge.
- Behavior that mirrors WordPress is checked against captured, privacy-redacted WordPress output, not against memory of WordPress.
- Documentation (`docs/compatibility.md`, README, this folder's parent roadmap) is updated in the same pull request as the behavior it describes.

## Constraints

- No PHP, no cgo, no new dependency unless the design above names it and the task list records the decision.
- Every storage change is additive: no destructive schema change to a WordPress-owned table.
- Write paths pass content through the M10a policy and honor the capability model.
