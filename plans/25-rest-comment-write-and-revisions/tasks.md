# Implementation Plan: M25 — REST comment write, revisions and autosaves

## Overview

> **Replace the `501` stubs on `PUT`/`PATCH`/`DELETE /comments/{id}` with real handlers, and add `/posts/{id}/revisions` and `/posts/{id}/autosaves` (and the page equivalents) to REST.**
>
> Size M. Outline-depth plan: each task has one acceptance check, and the milestone is refined into bite-sized tasks before work starts.
>
> **Standing gate.** After every phase: `gofmt -l .` is empty, and `go vet ./...`, `go build ./...` and `go test ./...` pass. `TestBuiltinGolden` runs in every gate; a failure there is a stop, not an `-update`, unless the milestone changes that response on purpose and says so.

## Tasks

- [ ] 1. Write failing handler tests for comment update and delete, including the capability matrix.
  - **Acceptance:** Tests fail because the routes answer `501`.
- [ ] 2. Implement comment `PUT`/`PATCH`/`POST` and `DELETE` with trash and `force`.
  - **Acceptance:** Capability matrix and sanitization tests pass; replies are re-parented on force delete.
- [ ] 3. Implement revision list, read and force-delete routes.
  - **Acceptance:** Parent capability gate verified; non-revision-capable types answer `404`.
- [ ] 4. Implement autosave read and create routes.
  - **Acceptance:** An autosave never changes the parent's `post_content`.
- [ ] 5. Update the namespace index, `docs/compatibility.md` and the README REST section.
  - **Acceptance:** No doc says comment update/delete is `501`.
- [ ] 6. Final gate: run the standing gate and, for storage changes, the cross-vendor suite on MySQL and PostgreSQL.
  - **Acceptance:** all green; results recorded in the pull request.
