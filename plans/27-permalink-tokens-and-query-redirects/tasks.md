# Implementation Plan: M27 — Permalink tokens, query-string redirects and runtime reload

## Overview

> **Support the remaining `permalink_structure` tokens (`%category%`, `%author%`, `%hour%`, `%minute%`, `%second%`), redirect `?p=ID` and `?page_id=ID` to the canonical URL, serve `?rest_route=`, support the hour/minute/second forms of `?m=`, and apply a changed `permalink_structure` without a restart.**
>
> Size M. Outline-depth plan: each task has one acceptance check, and the milestone is refined into bite-sized tasks before work starts.
>
> **Standing gate.** After every phase: `gofmt -l .` is empty, and `go vet ./...`, `go build ./...` and `go test ./...` pass. `TestBuiltinGolden` runs in every gate; a failure there is a stop, not an `-update`, unless the milestone changes that response on purpose and says so.

## Tasks

- [ ] 1. Write classifier tests for each token and for the unsupported-structure message.
  - **Acceptance:** Tests fail for the unsupported tokens today.
- [ ] 2. Implement `%author%`, `%hour%`, `%minute%`, `%second%`.
  - **Acceptance:** Round-trip: build then classify returns the same row.
- [ ] 3. Implement `%category%` with the primary-category rule and `301` recovery.
  - **Acceptance:** Real-DB census fixture passes.
- [ ] 4. Implement `?p=`, `?page_id=` and `?rest_route=`.
  - **Acceptance:** Unpublished rows return `404`.
- [ ] 5. Implement `?m=` hour/minute/second forms.
  - **Acceptance:** Existing `?m=` tests unchanged.
- [ ] 6. Implement atomic structure reload.
  - **Acceptance:** Race-detector test: concurrent requests during a reload never see a half-built classifier.
- [ ] 7. Update README, `docs/compatibility.md` and the roadmap.
  - **Acceptance:** The README no longer says `%category%` is unsupported.
- [ ] 8. Final gate: run the standing gate and, for storage changes, the cross-vendor suite on MySQL and PostgreSQL.
  - **Acceptance:** all green; results recorded in the pull request.
