# M35 — Auth flows and WordPress login URLs: Design

## Overview

Add email login, lost-password and reset, optional registration, `/wp-login.php` and `/wp-admin/` redirects, and `X-WP-Nonce` cookie-auth semantics for REST.

**Size:** M. **Dependencies:** None.

## Approach

- Mail needs a new config block (`mail.smtp`) and an interface so tests use a fake. No outbound mail when unset; reset then answers `501`.
- Registration is off by default, matching `users_can_register`, and read from that option.
- Rate-limit login and reset by IP and account with a small in-memory limiter; document that multi-process deployments need a shared one.
- Do not write `session_tokens` usermeta; document the difference.

## Testing strategy

- Handler, service and contract tests follow the existing patterns in the packages named above. Storage changes run the cross-vendor suite on SQLite, and on throwaway MySQL 8.0 and PostgreSQL 16 containers before merge.
- Behavior that mirrors WordPress is checked against captured, privacy-redacted WordPress output, not against memory of WordPress.
- Documentation (`docs/compatibility.md`, README, this folder's parent roadmap) is updated in the same pull request as the behavior it describes.

## Constraints

- No PHP, no cgo, no new dependency unless the design above names it and the task list records the decision.
- Every storage change is additive: no destructive schema change to a WordPress-owned table.
- Write paths pass content through the M10a policy and honor the capability model.
