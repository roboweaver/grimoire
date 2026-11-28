# Implementation Plan: M26 — Front-end search, template hierarchy, password protection and sticky posts

## Overview

> **Serve `/?s=`, add the missing WordPress template candidates (`single-{type}`, `page-{slug}`, `front-page`, `home`, `404`, `search`, `category-{slug}`, `_wp_page_template`), gate password-protected posts, and float sticky posts on the home page.**
>
> Size M. Outline-depth plan: each task has one acceptance check, and the milestone is refined into bite-sized tasks before work starts.
>
> **Standing gate.** After every phase: `gofmt -l .` is empty, and `go vet ./...`, `go build ./...` and `go test ./...` pass. `TestBuiltinGolden` runs in every gate; a failure there is a stop, not an `-update`, unless the milestone changes that response on purpose and says so.

## Tasks

- [ ] 1. Write a failing test that shows a password-protected published post's body is served today.
  - **Acceptance:** Test fails against `main`; the result is recorded here.
- [ ] 2. Implement the password gate for public render and REST.
  - **Acceptance:** Anonymous requests never contain the body; the correct password unlocks it.
- [ ] 3. Replace the fixed hierarchy map with a candidate resolver and add the new kinds.
  - **Acceptance:** Table-driven resolver tests; `TestBuiltinGolden` unchanged.
- [ ] 4. Add the `404` template and wire unmatched routes to it.
  - **Acceptance:** Unknown path returns `404` with the theme's 404 body.
- [ ] 5. Implement sticky ordering on the first home page.
  - **Acceptance:** Seeded `sticky_posts` option floats those posts once; page 2 and archives are unchanged.
- [ ] 6. Add `/?s=` handler, `search` template, pagination and escaping.
  - **Acceptance:** Handler test covers match, no match and hostile input.
- [ ] 7. Add default-theme `search`, `404`, `front-page` and `home` templates and update `docs/compatibility.md`.
  - **Acceptance:** Default theme renders each; docs list the new candidates.
- [ ] 8. Final gate: run the standing gate and, for storage changes, the cross-vendor suite on MySQL and PostgreSQL.
  - **Acceptance:** all green; results recorded in the pull request.
