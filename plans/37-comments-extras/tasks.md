# Implementation Plan: M37 — Comment extras: avatars, trash view, discussion options, pingbacks

## Overview

> **Add avatars, the admin comment Trash view, `comment_moderation` and disallowed-word handling, flood control and optional pingback and trackback receipt.**
>
> Size M. Outline-depth plan: each task has one acceptance check, and the milestone is refined into bite-sized tasks before work starts.
>
> **Standing gate.** After every phase: `gofmt -l .` is empty, and `go vet ./...`, `go build ./...` and `go test ./...` pass. `TestBuiltinGolden` runs in every gate; a failure there is a stop, not an `-update`, unless the milestone changes that response on purpose and says so.

## Tasks

- [ ] 1. Add avatar URL helper and template data.
  - **Acceptance:** Hash and options tests.
- [ ] 2. Add the admin comment Trash view.
  - **Acceptance:** Frontend tests as for M22's post trash view.
- [ ] 3. Implement discussion options and flood control.
  - **Acceptance:** Each option has a table test.
- [ ] 4. Implement trackback POST receipt behind a flag.
  - **Acceptance:** Off by default.
- [ ] 5. Update docs.
  - **Acceptance:** Known-gaps entry for the comment Trash view removed.
- [ ] 6. Final gate: run the standing gate and, for storage changes, the cross-vendor suite on MySQL and PostgreSQL.
  - **Acceptance:** all green; results recorded in the pull request.
