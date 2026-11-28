# M37 — Comment extras: avatars, trash view, discussion options, pingbacks: Design

## Overview

Add avatars, the admin comment Trash view, `comment_moderation` and disallowed-word handling, flood control and optional pingback and trackback receipt.

**Size:** M. **Dependencies:** M25 (comment trash rows).

## Approach

- Avatars: Gravatar URL only (SHA-256 or MD5 of the lower-cased email per Gravatar's current docs); no outbound request from the server.
- Discussion options are read at startup and reloaded with the same mechanism as M27.
- Pingback receipt is an XML-RPC method, so it ties to the Tier 3 XML-RPC decision; plan only trackback POST here and defer pingbacks.

## Testing strategy

- Handler, service and contract tests follow the existing patterns in the packages named above. Storage changes run the cross-vendor suite on SQLite, and on throwaway MySQL 8.0 and PostgreSQL 16 containers before merge.
- Behavior that mirrors WordPress is checked against captured, privacy-redacted WordPress output, not against memory of WordPress.
- Documentation (`docs/compatibility.md`, README, this folder's parent roadmap) is updated in the same pull request as the behavior it describes.

## Constraints

- No PHP, no cgo, no new dependency unless the design above names it and the task list records the decision.
- Every storage change is additive: no destructive schema change to a WordPress-owned table.
- Write paths pass content through the M10a policy and honor the capability model.
