# M32 — Block parser and server-side block rendering: Design

## Overview

Parse block markup, render core static and dynamic blocks on the server, and add the REST `blocks`, `block-types` and `block-renderer` endpoints.

**Size:** L. **Dependencies:** M29 (shortcodes), M24 (REST types).

## Approach

- `internal/blocks` parser (a Go port of `WP_Block_Parser` behavior, tested on vectors) and a registry of Go renderers reachable from `pkg/extensions`.
- Block `block.json` metadata for core blocks is embedded as data; do not fetch it at run time.
- Rendering runs after M29 shortcode expansion order as WordPress does (blocks first, then shortcodes in `core/shortcode`); verify against core before coding.
- Output of a dynamic block is trusted server output, not user input; it still escapes every value it takes from attributes.

## Testing strategy

- Handler, service and contract tests follow the existing patterns in the packages named above. Storage changes run the cross-vendor suite on SQLite, and on throwaway MySQL 8.0 and PostgreSQL 16 containers before merge.
- Behavior that mirrors WordPress is checked against captured, privacy-redacted WordPress output, not against memory of WordPress.
- Documentation (`docs/compatibility.md`, README, this folder's parent roadmap) is updated in the same pull request as the behavior it describes.

## Constraints

- No PHP, no cgo, no new dependency unless the design above names it and the task list records the decision.
- Every storage change is additive: no destructive schema change to a WordPress-owned table.
- Write paths pass content through the M10a policy and honor the capability model.
