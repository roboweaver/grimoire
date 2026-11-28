# Implementation Plan: M30 — termmeta, links and REST meta fields

## Overview

> **Add the `termmeta` and `links` tables, a Go equivalent of `register_meta`, and `meta` fields in REST for posts, users, comments and terms.**
>
> Size M. Outline-depth plan: each task has one acceptance check, and the milestone is refined into bite-sized tasks before work starts.
>
> **Standing gate.** After every phase: `gofmt -l .` is empty, and `go vet ./...`, `go build ./...` and `go test ./...` pass. `TestBuiltinGolden` runs in every gate; a failure there is a stop, not an `-update`, unless the milestone changes that response on purpose and says so.

## Tasks

- [ ] 1. Write migration and contract tests for both tables on SQLite, MySQL and PostgreSQL.
  - **Acceptance:** Run against throwaway MySQL 8.0 and PostgreSQL 16 containers as M23 did.
- [ ] 2. Add `TermMetaRepository` and `LinkRepository` ports and wprepo implementations.
  - **Acceptance:** Contract suite green on all vendors.
- [ ] 3. Add the meta registry and sanitizer table.
  - **Acceptance:** Unregistered keys are invisible to REST.
- [ ] 4. Add `meta` to REST posts, pages, users, comments and terms.
  - **Acceptance:** Round-trip tests per resource type.
- [ ] 5. Delete termmeta on term delete.
  - **Acceptance:** Counts and orphan rows verified.
- [ ] 6. Update docs; remove 'term-side post meta' from the open list.
  - **Acceptance:** Roadmap and gap analysis agree.
- [ ] 7. Final gate: run the standing gate and, for storage changes, the cross-vendor suite on MySQL and PostgreSQL.
  - **Acceptance:** all green; results recorded in the pull request.
