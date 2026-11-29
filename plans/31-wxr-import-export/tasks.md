# Implementation Plan: M31 — WXR import and export

## Overview

> **Add `grimoire-cli import` and `grimoire-cli export` for the WordPress eXtended RSS format, so a site can move without sharing a database.**
>
> Size L. Outline-depth plan: each task has one acceptance check, and the milestone is refined into bite-sized tasks before work starts.
>
> **Standing gate.** After every phase: `gofmt -l .` is empty, and `go vet ./...`, `go build ./...` and `go test ./...` pass. `TestBuiltinGolden` runs in every gate; a failure there is a stop, not an `-update`, unless the milestone changes that response on purpose and says so.

## Tasks

- [ ] 1. Write WXR fixtures: one exported by WordPress (redacted) and one by grimoire.
  - **Acceptance:** Fixtures committed under `internal/wxr/testdata`.
- [ ] 2. Implement the streaming reader and model.
  - **Acceptance:** Reads both fixtures; malformed input returns a located error.
- [ ] 3. Implement export.
  - **Acceptance:** Output parses in the reader and matches the WordPress fixture structure.
- [ ] 4. Implement import with dry-run, ID mapping and duplicate handling.
  - **Acceptance:** Round trip equals the source on SQLite, MySQL, PostgreSQL.
- [ ] 5. Implement optional attachment fetch with safeguards.
  - **Acceptance:** Blocked hosts and oversize files are refused.
- [ ] 6. Document in `docs/cli.md` and the user guide.
  - **Acceptance:** Command reference lists the new flags.
- [ ] 7. Final gate: run the standing gate and, for storage changes, the cross-vendor suite on MySQL and PostgreSQL.
  - **Acceptance:** all green; results recorded in the pull request.
