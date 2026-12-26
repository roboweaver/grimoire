# Requirements Document

M35 — Auth flows and WordPress login URLs

## Introduction

> **Status: 📝 Planned (outline depth).** Written against `main` at `db4f34b` (M23 shipped). It needs a refinement pass before implementation, in the same way the roadmap's M9 and M10 did.

Add email login, lost-password and reset, optional registration, `/wp-login.php` and `/wp-admin/` redirects, and `X-WP-Nonce` cookie-auth semantics for REST.

**Size:** M. **Source:** `plans/wordpress-core-parity-roadmap/remaining-work.md`, Tier 2 item 17. **Depends on:** None.

**The gap.** Login is by `user_login` only. No lost-password or registration flow exists. `/wp-login.php` and `/wp-admin/` are not routes (only `/login` and `/logout`; `/wp-admin/` appears only in tests). Sessions use grimoire's own table, not `session_tokens` usermeta.

**Verified against the code at that commit.**

- Verified: `web/admin/src/App.tsx` has no user-management route; users are managed only through REST and `grimoire-cli createadmin`. M38 owns the UI.

## Requirements

### Requirement 1

**User story:** As a user, I want to sign in with my email.

#### Acceptance criteria

1. WHEN the login field contains `@` and matches one `user_email`, THEN the system SHALL authenticate that user; ambiguous or missing matches SHALL return the same generic error as a wrong password.

### Requirement 2

**User story:** As a user, I want to reset a lost password.

#### Acceptance criteria

1. WHEN a user requests a reset, THEN the system SHALL store a hashed key and expiry in `user_activation_key` as WordPress does, send an email through a configured SMTP sender, and answer identically whether or not the account exists.
2. WHEN the key is valid and unexpired, THEN the system SHALL allow setting a new `$wp$` password and SHALL invalidate sessions for that user.

### Requirement 3

**User story:** As a site owner, I want old bookmarks to work.

#### Acceptance criteria

1. WHEN a client requests `/wp-login.php` or `/wp-admin/`, THEN the system SHALL redirect to `/login` or the admin SPA, preserving `redirect_to` only if it is a same-origin path. The admin SPA is at the configured `admin.path` (default `/grimoire-admin`, set by the admin-path change; not `/admin`), so `/wp-admin/` redirects there.

### Requirement 4

**User story:** As a REST client in a browser, I want cookie auth with a nonce.

#### Acceptance criteria

1. WHEN a cookie-authenticated REST write lacks a valid `X-WP-Nonce` or `_wpnonce`, THEN the system SHALL treat the request as anonymous, as WordPress does.

## Out of scope

- OAuth, JWT, two-factor.
- Multisite signup.

## Open questions

- Is sending mail acceptable for a single static binary? It adds an SMTP config and credential.
