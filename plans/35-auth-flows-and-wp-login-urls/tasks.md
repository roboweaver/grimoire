# Implementation Plan: M35 — Auth flows and WordPress login URLs

## Overview

> **Add email login, lost-password and reset, optional registration, `/wp-login.php` and `/wp-admin/` redirects, and `X-WP-Nonce` cookie-auth semantics for REST.**
>
> Size M. Outline-depth plan: each task has one acceptance check, and the milestone is refined into bite-sized tasks before work starts.
>
> **Standing gate.** After every phase: `gofmt -l .` is empty, and `go vet ./...`, `go build ./...` and `go test ./...` pass. `TestBuiltinGolden` runs in every gate; a failure there is a stop, not an `-update`, unless the milestone changes that response on purpose and says so.

## Tasks

- [ ] 1. Write failing tests for email login and enumeration-safe errors.
  - **Acceptance:** Same status and body for unknown and wrong-password cases.
- [ ] 2. Implement lost-password and reset with SMTP interface and fake.
  - **Acceptance:** Key hash, expiry and single use verified.
- [ ] 3. Implement `/wp-login.php` and `/wp-admin/` redirects with open-redirect guards.
  - **Acceptance:** Absolute and protocol-relative `redirect_to` rejected.
- [ ] 4. Implement nonce handling for cookie-auth REST.
  - **Acceptance:** Missing nonce downgrades to anonymous.
- [ ] 5. Implement registration gated on `users_can_register`.
  - **Acceptance:** Off by default; new users get `default_role`.
- [ ] 6. Add rate limiting and docs.
  - **Acceptance:** Limiter tests and a doc note on multi-process limits.
- [ ] 7. Final gate: run the standing gate and, for storage changes, the cross-vendor suite on MySQL and PostgreSQL.
  - **Acceptance:** all green; results recorded in the pull request.
