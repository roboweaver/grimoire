# Requirements Document

M27 — Permalink tokens, query-string redirects and runtime reload

## Introduction

> **Status: 📝 Planned (outline depth).** Written against `main` at `db4f34b` (M23 shipped). It needs a refinement pass before implementation, in the same way the roadmap's M9 and M10 did.

Support the remaining `permalink_structure` tokens (`%category%`, `%author%`, `%hour%`, `%minute%`, `%second%`), redirect `?p=ID` and `?page_id=ID` to the canonical URL, serve `?rest_route=`, support the hour/minute/second forms of `?m=`, and apply a changed `permalink_structure` without a restart.

**Size:** M. **Source:** `plans/wordpress-core-parity-roadmap/remaining-work.md`, Tier 1 item 8. **Depends on:** None.

**The gap.** Today a structure with `%category%` or `%author%` falls back to the flat route with a startup `WARN`. Changing `permalink_structure` needs a restart because options are read once. README and `docs/compatibility.md` list both.

**Verified against the code at that commit.**

- Verified: no handler reads `p`, `page_id` or `rest_route` query values (searched `internal/web` and `internal/routing`). Sites linked by `?p=123` get a `404` today.
- `?m=` hour/minute/second forms and `?m=` off the home route are listed as open in M16.

## Requirements

### Requirement 1

**User story:** As a site owner, I want any WordPress permalink structure to work, so that existing URLs keep resolving.

#### Acceptance criteria

1. WHEN `permalink_structure` contains `%category%`, THEN the system SHALL resolve and build URLs with the post's primary category path (lowest term ID, as WordPress does when none is set) and `301` other forms to it.
2. WHEN it contains `%author%`, THEN the system SHALL use the author's `user_nicename`.
3. WHEN it contains `%hour%`, `%minute%` or `%second%`, THEN the system SHALL match and build them with two digits.
4. The startup `WARN` and `migrate -check` message SHALL name only structures that remain unsupported.

### Requirement 2

**User story:** As a visitor with an old link, I want `?p=ID` and `?page_id=ID` to work.

#### Acceptance criteria

1. WHEN a request to `/` has `p=ID` or `page_id=ID` for a published row, THEN the system SHALL answer `301` to the canonical URL and keep other query values.
2. IF the row is not published or does not exist, THEN the system SHALL answer `404` and SHALL NOT reveal that the row exists.

### Requirement 3

**User story:** As a REST client, I want `?rest_route=/wp/v2/posts` to work, so that sites without pretty permalinks keep working.

#### Acceptance criteria

1. WHEN `/` or `/index.php` receives `rest_route`, THEN the system SHALL dispatch to the same handler as `/wp-json{route}`.

### Requirement 4

**User story:** As an operator, I want a changed `permalink_structure` to take effect without a restart.

#### Acceptance criteria

1. WHEN the `permalink_structure`, `category_base` or `tag_base` option changes, THEN the system SHALL rebuild the classifier atomically for new requests within a bounded interval or on a signal, and in-flight requests SHALL finish on the old one.

## Out of scope

- Custom rewrite rules (`add_rewrite_rule`).
- Attachment pages.

## Open questions

- Should `/index.php/` prefixed structures (almost-pretty permalinks) be supported? WordPress supports them; no code handles them today.
