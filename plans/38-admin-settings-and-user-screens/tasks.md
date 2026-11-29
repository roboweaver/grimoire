# Implementation Plan: M38 — Admin settings, users and profile screens

## Overview

> **Add settings screens (General, Reading, Discussion, Permalinks, Media), user list and edit, profile, and taxonomy management to the Spectrum admin.**
>
> Size L. Outline-depth plan: each task has one acceptance check, and the milestone is refined into bite-sized tasks before work starts.
>
> **Standing gate.** After every phase: `gofmt -l .` is empty, and `go vet ./...`, `go build ./...` and `go test ./...` pass. `TestBuiltinGolden` runs in every gate; a failure there is a stop, not an `-update`, unless the milestone changes that response on purpose and says so.

## Tasks

- [ ] 1. Add the `menus:` theme key and render every declared location.
  - **Acceptance:** Default theme declares `primary`; behavior unchanged.
- [ ] 2. Settings screens.
  - **Acceptance:** Component tests; saving sends only changed fields.
- [ ] 3. Users list and edit.
  - **Acceptance:** Capability-hidden actions are absent, not disabled.
- [ ] 4. Profile and application passwords screen.
  - **Acceptance:** Create and revoke through `users/me/application-passwords`.
- [ ] 5. Term management screens.
  - **Acceptance:** Re-parent cycles are refused by the existing API and surfaced.
- [ ] 6. Menu location picker.
  - **Acceptance:** Assignment writes `nav_menu_locations` in the stored PHP-serialized shape.
- [ ] 7. Update the user guide.
  - **Acceptance:** Known-gaps list matches.
- [ ] 8. Final gate: run the standing gate and, for storage changes, the cross-vendor suite on MySQL and PostgreSQL.
  - **Acceptance:** all green; results recorded in the pull request.
