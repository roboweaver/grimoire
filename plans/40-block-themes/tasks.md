# Implementation Plan: M40 — Block themes, theme.json and full-site editing data

## Overview

> **Read `theme.json`, `templates/*.html`, `parts/*.html` and patterns, and serve the `wp_template`, `wp_template_part`, `wp_global_styles` and `wp_navigation` types and REST endpoints.**
>
> Size XL. Outline-depth plan: each task has one acceptance check, and the milestone is refined into bite-sized tasks before work starts.
>
> **Standing gate.** After every phase: `gofmt -l .` is empty, and `go vet ./...`, `go build ./...` and `go test ./...` pass. `TestBuiltinGolden` runs in every gate; a failure there is a stop, not an `-update`, unless the milestone changes that response on purpose and says so.

## Tasks

- [ ] 1. Write the full requirements and design once M32 ships.
  - **Acceptance:** This file is replaced by a bite-sized task list.
- [ ] 2. Pin the supported `theme.json` versions and a sample block theme for fixtures.
  - **Acceptance:** Fixture theme committed.
- [ ] 3. Implement `theme.json` to CSS.
  - **Acceptance:** Output compared to captured WordPress output for the fixture.
- [ ] 4. Implement template and part resolution and rendering.
  - **Acceptance:** Fixture theme renders its home, single and archive.
- [ ] 5. Register the template post types and REST endpoints.
  - **Acceptance:** Capability matrix.
- [ ] 6. Final gate: run the standing gate and, for storage changes, the cross-vendor suite on MySQL and PostgreSQL.
  - **Acceptance:** all green; results recorded in the pull request.
