# Implementation Plan: M24 — REST site and editor-boot endpoints

## Overview

> **Add the read-mostly `wp/v2` endpoints that WordPress clients call on start-up: `types`, `taxonomies`, `statuses`, `settings` (GET and PUT) and `search`, and confirm `users/me`.**
>
> Size M. Outline-depth plan: each task has one acceptance check, and the milestone is refined into bite-sized tasks before work starts.
>
> **Standing gate.** After every phase: `gofmt -l .` is empty, and `go vet ./...`, `go build ./...` and `go test ./...` pass. `TestBuiltinGolden` runs in every gate; a failure there is a stop, not an `-update`, unless the milestone changes that response on purpose and says so.

## Tasks

- [ ] 1. Check and, if missing, add `GET /users/me`; record the result in the tasks file.
  - **Acceptance:** A request with an Application Password returns the caller's own user in `context=edit`.
- [ ] 2. Implement `types` and `taxonomies` from the registry, with item routes and context handling.
  - **Acceptance:** Handler tests cover built-in and a config-declared type; an unknown type returns `404`.
- [ ] 3. Implement `statuses`.
  - **Acceptance:** Anonymous callers see only public statuses.
- [ ] 4. Implement `settings` GET with the allow-list and option-to-field mapping.
  - **Acceptance:** Each field round-trips against a seeded options table on SQLite, MySQL and PostgreSQL.
- [ ] 5. Implement `settings` PUT/PATCH with validation and sanitizing.
  - **Acceptance:** Capability matrix test: only `manage_options` writes; invalid values change nothing.
- [ ] 6. Implement `search` with pagination headers and capability filtering.
  - **Acceptance:** A draft and a password-protected row never appear for an anonymous caller.
- [ ] 7. Add the new routes to `/wp-json/` and `/wp-json/wp/v2/` index output and update `docs/compatibility.md`.
  - **Acceptance:** Index golden test updated deliberately; docs no longer say `types`/`taxonomies` are missing.
- [ ] 8. Final gate: run the standing gate and, for storage changes, the cross-vendor suite on MySQL and PostgreSQL.
  - **Acceptance:** all green; results recorded in the pull request.
