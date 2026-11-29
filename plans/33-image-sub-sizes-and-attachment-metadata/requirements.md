# Requirements Document

M33 — Image sub-size generation and attachment metadata

## Introduction

> **Status: 📝 Planned (outline depth).** Written against `main` at `db4f34b` (M23 shipped). It needs a refinement pass before implementation, in the same way the roadmap's M9 and M10 did.

Generate the registered image sizes and `_wp_attachment_metadata` on upload, read image dimensions and EXIF, and re-point child attachments on media delete.

**Size:** M. **Source:** `plans/wordpress-core-parity-roadmap/remaining-work.md`, Tier 2 item 13, plus known gap 1. **Depends on:** None.

**The gap.** Upload stores the file and an attachment row. M23 deletes size files that already exist but nothing creates them. Child attachments keep their `post_parent` pointing at a deleted attachment.

**Verified against the code at that commit.**

- Verified: no image decoding (`image.Decode`, `image/jpeg`, `image/png`, `x/image`, or any resize library) in non-test code. `go.mod` has no imaging dependency. Uploads therefore get no sub-sizes and no `sizes` metadata; `srcset` in `content.rendered` (M10.D) works only for media already processed by WordPress.

## Requirements

### Requirement 1

**User story:** As an editor, I want uploaded images to get WordPress's sizes.

#### Acceptance criteria

1. WHEN an allowed image (JPEG, PNG, GIF, WebP) is uploaded, THEN the system SHALL write `thumbnail`, `medium`, `medium_large` and `large` files per the `*_size_w`, `*_size_h` and `thumbnail_crop` options and write `_wp_attachment_metadata` in WordPress's serialized shape (`width`, `height`, `file`, `filesize`, `sizes`, `image_meta`).
2. WHEN an image is smaller than a size, THEN the system SHALL NOT create that size.
3. WHEN an image exceeds 2560 px on its long side, THEN the system SHALL produce the `-scaled` file and record `original_image`, as WordPress does.
4. The system SHALL keep all written paths inside `media.uploads_dir` through `internal/safepath`.
5. IF decoding fails, THEN the system SHALL keep the upload, write no sizes, and log a warning.

### Requirement 2

**User story:** As an editor, I want child attachments kept when a parent attachment is deleted.

#### Acceptance criteria

1. WHEN an attachment that is the `post_parent` of other attachments is deleted, THEN the system SHALL re-point those rows to the deleted row's parent.

## Out of scope

- Image editing endpoint.
- PDF and video poster generation.
- Regenerating sizes for existing media (`grimoire-cli media regenerate` is a later add).

## Open questions

- Allow `x/image` as a new dependency? The repo has kept the dependency list short.
