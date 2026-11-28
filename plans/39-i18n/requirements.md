# Requirements Document

M39 — Internationalization and localization

## Introduction

> **Status: 📝 Planned (outline depth).** Written against `main` at `db4f34b` (M23 shipped). It needs a refinement pass before implementation, in the same way the roadmap's M9 and M10 did.

Load `.mo` translation files and honor the `WPLANG` option for core strings in the admin, default theme and REST error messages.

**Size:** M. **Source:** `plans/wordpress-core-parity-roadmap/remaining-work.md`, Tier 2 item 20. **Depends on:** None.

**The gap.** No `.mo` or `.po` loading and no `WPLANG` option handling exists. All strings are English.

**Verified against the code at that commit.**

- Verified: no `gettext`, `WPLANG`, `.mo` or locale handling in the Go code (`internal/`, `pkg/`, `cmd/`). The admin SPA strings were not audited one by one.

## Requirements

### Requirement 1

**User story:** As a site owner, I want the site language to follow `WPLANG`.

#### Acceptance criteria

1. WHEN `WPLANG` is set and a matching `.mo` exists in `wp-content/languages`, THEN the system SHALL load it and translate the default theme and REST messages.
2. WHEN the file is missing, THEN the system SHALL use English without error.
3. The system SHALL expose `language` in REST `settings` and `<html lang>` on the public site.

### Requirement 2

**User story:** As an admin user, I want the admin in my locale.

#### Acceptance criteria

1. WHEN a user has a `locale` usermeta value, THEN the admin SHALL use it for UI strings.

## Out of scope

- Translation downloads from wordpress.org.
- RTL stylesheets for the admin.

## Open questions

- None recorded.
