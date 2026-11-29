# M34 — Options fidelity, transients and cron compatibility: Design

## Overview

Handle option `autoload`, transients (`_transient_*`, `_site_transient_*`) and the `cron` option, and add a compiled-Go equivalent of `wp_schedule_event`.

**Size:** M. **Dependencies:** M24 (settings allow-list).

## Approach

- Cron option write conflicts with a live WordPress that also runs `wp-cron.php`. Default: grimoire runs only events whose hook it registered; it never runs or removes others. Document this shared-database rule.
- Locking uses the `doing_cron` option pattern WordPress uses, or a grimoire-owned row; decide in design.
- Object cache: provide an in-process cache interface behind the option reader, no external cache, until a need is shown.

## Testing strategy

- Handler, service and contract tests follow the existing patterns in the packages named above. Storage changes run the cross-vendor suite on SQLite, and on throwaway MySQL 8.0 and PostgreSQL 16 containers before merge.
- Behavior that mirrors WordPress is checked against captured, privacy-redacted WordPress output, not against memory of WordPress.
- Documentation (`docs/compatibility.md`, README, this folder's parent roadmap) is updated in the same pull request as the behavior it describes.

## Constraints

- No PHP, no cgo, no new dependency unless the design above names it and the task list records the decision.
- Every storage change is additive: no destructive schema change to a WordPress-owned table.
- Write paths pass content through the M10a policy and honor the capability model.
