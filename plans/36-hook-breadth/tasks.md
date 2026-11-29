# Implementation Plan: M36 — Hook breadth in pkg/extensions

## Overview

> **Add priorities and removal to the hook registry and a documented set of named hooks matching the most-used WordPress hooks.**
>
> Size L. Outline-depth plan: each task has one acceptance check, and the milestone is refined into bite-sized tasks before work starts.
>
> **Standing gate.** After every phase: `gofmt -l .` is empty, and `go vet ./...`, `go build ./...` and `go test ./...` pass. `TestBuiltinGolden` runs in every gate; a failure there is a stop, not an `-update`, unless the milestone changes that response on purpose and says so.

## Tasks

- [ ] 1. Add priority and handle-based removal with tests for ordering.
  - **Acceptance:** Order tests including equal priority.
- [ ] 2. Add panic isolation.
  - **Acceptance:** A panicking callback is logged; later callbacks still run.
- [ ] 3. Fire `save_post`, `transition_post_status`, `delete_post`, `wp_trash_post`.
  - **Acceptance:** Each fires once per operation in REST, admin and import paths.
- [ ] 4. Fire `the_content`, `the_title`, `the_excerpt`, `pre_get_posts`.
  - **Acceptance:** Filters change rendered output in a test.
- [ ] 5. Fire comment, user and request hooks.
  - **Acceptance:** Payload tests.
- [ ] 6. Write `docs/extensions.md`.
  - **Acceptance:** Every hook listed with payload and firing point.
- [ ] 7. Final gate: run the standing gate and, for storage changes, the cross-vendor suite on MySQL and PostgreSQL.
  - **Acceptance:** all green; results recorded in the pull request.
