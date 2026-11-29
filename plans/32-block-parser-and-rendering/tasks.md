# Implementation Plan: M32 — Block parser and server-side block rendering

## Overview

> **Parse block markup, render core static and dynamic blocks on the server, and add the REST `blocks`, `block-types` and `block-renderer` endpoints.**
>
> Size L. Outline-depth plan: each task has one acceptance check, and the milestone is refined into bite-sized tasks before work starts.
>
> **Standing gate.** After every phase: `gofmt -l .` is empty, and `go vet ./...`, `go build ./...` and `go test ./...` pass. `TestBuiltinGolden` runs in every gate; a failure there is a stop, not an `-update`, unless the milestone changes that response on purpose and says so.

## Tasks

- [ ] 1. Port the block grammar and write vector tests.
  - **Acceptance:** Parser round-trips every vector to the same bytes when no block is edited.
- [ ] 2. Add the renderer registry and the render step.
  - **Acceptance:** Unknown blocks keep their saved HTML.
- [ ] 3. Implement the listed core dynamic blocks.
  - **Acceptance:** Output matches captured WordPress HTML for fixtures.
- [ ] 4. Add `block-types`, `blocks` and `block-renderer` endpoints.
  - **Acceptance:** Capability matrix and shape tests.
- [ ] 5. Replace the comment-stripping pattern in `content.rendered` with the parser.
  - **Acceptance:** M10.D tests still pass.
- [ ] 6. Update docs.
  - **Acceptance:** Roadmap lists blocks as shipped or partial with the exact block list.
- [ ] 7. Final gate: run the standing gate and, for storage changes, the cross-vendor suite on MySQL and PostgreSQL.
  - **Acceptance:** all green; results recorded in the pull request.
