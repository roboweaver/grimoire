# Requirements Document

M30 — termmeta, links and REST meta fields

## Introduction

> **Status: 📝 Planned (outline depth).** Written against `main` at `db4f34b` (M23 shipped). It needs a refinement pass before implementation, in the same way the roadmap's M9 and M10 did.

Add the `termmeta` and `links` tables, a Go equivalent of `register_meta`, and `meta` fields in REST for posts, users, comments and terms.

**Size:** M. **Source:** `plans/wordpress-core-parity-roadmap/remaining-work.md`, Tier 1 item 10. **Depends on:** None. M31 depends on this.

**The gap.** Migrations create no `termmeta` or `links` table (searched `internal/storage/migrations`). The known-gaps list names term-side post meta. REST items do not expose `meta`.

**Verified against the code at that commit.**

- Verified: the only meta tables present are `postmeta`, `usermeta`, `commentmeta`.

## Requirements

### Requirement 1

**User story:** As an operator, I want existing `termmeta` and `links` rows readable.

#### Acceptance criteria

1. WHEN a WordPress database contains `{prefix}termmeta` or `{prefix}links`, THEN `migrate -check` SHALL report them present and the repositories SHALL read them.
2. WHEN the tables do not exist, THEN the overlay migration SHALL create them with `IF NOT EXISTS` and no `ALTER TABLE` on existing tables.

### Requirement 2

**User story:** As a REST client, I want `meta` on items.

#### Acceptance criteria

1. WHEN a meta key is registered with `show_in_rest`, THEN the system SHALL include it under `meta` in the item and accept it on write, with the registered type, `single` flag and sanitizer.
2. WHEN a key is not registered, THEN the system SHALL NOT expose or write it over REST.
3. Protected keys (leading underscore) SHALL be refused unless registered.

### Requirement 3

**User story:** As a term editor, I want term meta deleted with the term.

#### Acceptance criteria

1. WHEN a term is deleted, THEN the system SHALL delete its `termmeta` rows in the same transaction.

## Out of scope

- A Links Manager UI.
- Multisite `sitemeta`.

## Open questions

- None recorded.
