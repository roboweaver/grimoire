# Implementation Plan: M34 — Options fidelity, transients and cron compatibility

## Overview

> **Handle option `autoload`, transients (`_transient_*`, `_site_transient_*`) and the `cron` option, and add a compiled-Go equivalent of `wp_schedule_event`.**
>
> Size M. Outline-depth plan: each task has one acceptance check, and the milestone is refined into bite-sized tasks before work starts.
>
> **Standing gate.** After every phase: `gofmt -l .` is empty, and `go vet ./...`, `go build ./...` and `go test ./...` pass. `TestBuiltinGolden` runs in every gate; a failure there is a stop, not an `-update`, unless the milestone changes that response on purpose and says so.

## Tasks

- [ ] 1. Write tests for `autoload` preservation on update.
  - **Acceptance:** Fails today if update resets autoload.
- [ ] 2. Implement transient reads with expiry.
  - **Acceptance:** Expired rows read as absent.
- [ ] 3. Implement `cron` option parse and serialize round trip.
  - **Acceptance:** A WordPress-written `cron` value survives unchanged.
- [ ] 4. Implement `ScheduleEvent` and the dispatcher.
  - **Acceptance:** Two-process lock test on SQLite file and MySQL.
- [ ] 5. Document the shared-database rule.
  - **Acceptance:** `docs/compatibility.md` states what grimoire runs and leaves alone.
- [ ] 6. Final gate: run the standing gate and, for storage changes, the cross-vendor suite on MySQL and PostgreSQL.
  - **Acceptance:** all green; results recorded in the pull request.
