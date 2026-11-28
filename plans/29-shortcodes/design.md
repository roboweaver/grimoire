# M29 — Shortcodes: Design

## Overview

Parse `[shortcode]` syntax in post content and apply a compiled Go registry with the core shortcodes `gallery`, `caption`, `audio`, `video` and `embed`.

**Size:** M. **Dependencies:** None. M32 builds on it.

## Approach

- Port WordPress's `get_shortcode_regex` grammar into `internal/shortcode`, with a table-driven test taken from WordPress's own unit-test vectors (paraphrased, not copied, for licensing).
- Run expansion at render time, after the M10a-sanitized content is read, so stored content is unchanged. Output is not re-sanitized by tier B, so handlers must escape their own output; document this.
- `embed` needs an oEmbed provider call, which adds outbound HTTP; implement it with an allow-list and a timeout, or ship it as a link until a decision is made (open question).
- Stored content does not change, so there is no backfill.

## Testing strategy

- Handler, service and contract tests follow the existing patterns in the packages named above. Storage changes run the cross-vendor suite on SQLite, and on throwaway MySQL 8.0 and PostgreSQL 16 containers before merge.
- Behavior that mirrors WordPress is checked against captured, privacy-redacted WordPress output, not against memory of WordPress.
- Documentation (`docs/compatibility.md`, README, this folder's parent roadmap) is updated in the same pull request as the behavior it describes.

## Constraints

- No PHP, no cgo, no new dependency unless the design above names it and the task list records the decision.
- Every storage change is additive: no destructive schema change to a WordPress-owned table.
- Write paths pass content through the M10a policy and honor the capability model.
