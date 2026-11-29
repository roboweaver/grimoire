# Implementation Plan: M29 — Shortcodes

## Overview

> **Parse `[shortcode]` syntax in post content and apply a compiled Go registry with the core shortcodes `gallery`, `caption`, `audio`, `video` and `embed`.**
>
> Size M. Outline-depth plan: each task has one acceptance check, and the milestone is refined into bite-sized tasks before work starts.
>
> **Standing gate.** After every phase: `gofmt -l .` is empty, and `go vet ./...`, `go build ./...` and `go test ./...` pass. `TestBuiltinGolden` runs in every gate; a failure there is a stop, not an `-update`, unless the milestone changes that response on purpose and says so.

## Tasks

- [ ] 1. Port and test the shortcode grammar.
  - **Acceptance:** All grammar vectors pass, including nested and unclosed cases.
- [ ] 2. Add the registry to `pkg/extensions` and the render pipeline step.
  - **Acceptance:** A test handler runs inside `content.rendered` and the HTML template output.
- [ ] 3. Implement `caption`, `gallery`, `audio`, `video`.
  - **Acceptance:** Output matches captured WordPress HTML for fixtures.
- [ ] 4. Implement `embed` as decided.
  - **Acceptance:** No outbound request without the decision recorded.
- [ ] 5. Document the registry and escaping rule in `docs/compatibility.md`.
  - **Acceptance:** Doc names the registration API.
- [ ] 6. Final gate: run the standing gate and, for storage changes, the cross-vendor suite on MySQL and PostgreSQL.
  - **Acceptance:** all green; results recorded in the pull request.
