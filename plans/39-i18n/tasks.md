# Implementation Plan: M39 — Internationalization and localization

## Overview

> **Load `.mo` translation files and honor the `WPLANG` option for core strings in the admin, default theme and REST error messages.**
>
> Size M. Outline-depth plan: each task has one acceptance check, and the milestone is refined into bite-sized tasks before work starts.
>
> **Standing gate.** After every phase: `gofmt -l .` is empty, and `go vet ./...`, `go build ./...` and `go test ./...` pass. `TestBuiltinGolden` runs in every gate; a failure there is a stop, not an `-update`, unless the milestone changes that response on purpose and says so.

## Tasks

- [ ] 1. Write the `.mo` reader with fixtures from several locales.
  - **Acceptance:** Plural rules tested.
- [ ] 2. Wire translations into render and REST errors.
  - **Acceptance:** A fixture locale changes default-theme output.
- [ ] 3. Extract admin strings and load a catalog.
  - **Acceptance:** Missing keys fall back to English.
- [ ] 4. Expose `language` and `lang` attributes.
  - **Acceptance:** REST and HTML tests.
- [ ] 5. Document where to place language files.
  - **Acceptance:** User guide section.
- [ ] 6. Final gate: run the standing gate and, for storage changes, the cross-vendor suite on MySQL and PostgreSQL.
  - **Acceptance:** all green; results recorded in the pull request.
