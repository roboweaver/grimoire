# Implementation Plan: M33 — Image sub-size generation and attachment metadata

## Overview

> **Generate the registered image sizes and `_wp_attachment_metadata` on upload, read image dimensions and EXIF, and re-point child attachments on media delete.**
>
> Size M. Outline-depth plan: each task has one acceptance check, and the milestone is refined into bite-sized tasks before work starts.
>
> **Standing gate.** After every phase: `gofmt -l .` is empty, and `go vet ./...`, `go build ./...` and `go test ./...` pass. `TestBuiltinGolden` runs in every gate; a failure there is a stop, not an `-update`, unless the milestone changes that response on purpose and says so.

## Tasks

- [ ] 1. Decide and record the dependency (`golang.org/x/image`) in `design.md`.
  - **Acceptance:** Dependency added once, in `go.mod`, with no cgo.
- [ ] 2. Write failing tests for size computation (crop, no-upscale, scaled).
  - **Acceptance:** Pure function tests on sample dimensions.
- [ ] 3. Implement resize and file write in the upload service.
  - **Acceptance:** Uploaded fixtures produce the expected files and metadata.
- [ ] 4. Write `_wp_attachment_metadata` and read it back through the M23 reader.
  - **Acceptance:** Delete removes every generated file.
- [ ] 5. Re-point child attachments on delete.
  - **Acceptance:** Contract test on all vendors.
- [ ] 6. Add a pixel cap and a corrupt-file test.
  - **Acceptance:** A decompression-bomb fixture is rejected without large allocation.
- [ ] 7. Update docs.
  - **Acceptance:** README and `docs/compatibility.md` state that uploads generate sizes.
- [ ] 8. Final gate: run the standing gate and, for storage changes, the cross-vendor suite on MySQL and PostgreSQL.
  - **Acceptance:** all green; results recorded in the pull request.
