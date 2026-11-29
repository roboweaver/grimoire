# M33 — Image sub-size generation and attachment metadata: Design

## Overview

Generate the registered image sizes and `_wp_attachment_metadata` on upload, read image dimensions and EXIF, and re-point child attachments on media delete.

**Size:** M. **Dependencies:** None.

## Approach

- Dependency decision: `golang.org/x/image` (BSD-3, official) for WebP and resize kernels plus the standard library for JPEG, PNG, GIF. No cgo, so the single static binary holds. EXIF through a small pure-Go reader.
- Run in the upload path, bounded by a worker limit and a pixel cap to avoid decompression bombs.
- Metadata is serialized with `internal/php`; the M23 file-cleanup code already reads that shape, so create and delete become symmetric.
- Output need not be byte-identical to WordPress's GD/Imagick files; dimensions and file names must match.

## Testing strategy

- Handler, service and contract tests follow the existing patterns in the packages named above. Storage changes run the cross-vendor suite on SQLite, and on throwaway MySQL 8.0 and PostgreSQL 16 containers before merge.
- Behavior that mirrors WordPress is checked against captured, privacy-redacted WordPress output, not against memory of WordPress.
- Documentation (`docs/compatibility.md`, README, this folder's parent roadmap) is updated in the same pull request as the behavior it describes.

## Constraints

- No PHP, no cgo, no new dependency unless the design above names it and the task list records the decision.
- Every storage change is additive: no destructive schema change to a WordPress-owned table.
- Write paths pass content through the M10a policy and honor the capability model.
