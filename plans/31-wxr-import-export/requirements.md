# Requirements Document

M31 — WXR import and export

## Introduction

> **Status: 📝 Planned (outline depth).** Written against `main` at `db4f34b` (M23 shipped). It needs a refinement pass before implementation, in the same way the roadmap's M9 and M10 did.

Add `grimoire-cli import` and `grimoire-cli export` for the WordPress eXtended RSS format, so a site can move without sharing a database.

**Size:** L. **Source:** `plans/wordpress-core-parity-roadmap/remaining-work.md`, Tier 1 item 9. **Depends on:** M30 (termmeta), M25 (comment fields) helpful; M29 not required.

**The gap.** `grimoire-cli` has `migrate`, `seed`, `createadmin`, `sessions gc`, `podman` and `backfill-content` only. The only migration path is pointing grimoire at an existing WordPress database.

**Verified against the code at that commit.**

- Verified: no WXR reader or writer in `cmd/` or `internal/`.

## Requirements

### Requirement 1

**User story:** As a site owner, I want to export to WXR.

#### Acceptance criteria

1. WHEN I run `grimoire-cli export -config C -out file.xml`, THEN the system SHALL write WXR 1.2 containing authors, categories, tags, terms, posts, pages, attachments (as `attachment` items with URLs), comments, and post, term and comment meta.
2. The export SHALL exclude `revision` rows and sessions and SHALL NOT write password hashes.

### Requirement 2

**User story:** As a site owner, I want to import a WXR file.

#### Acceptance criteria

1. WHEN I run `grimoire-cli import -config C -in file.xml`, THEN the system SHALL create authors, terms, posts and comments, map old IDs to new IDs, and rewrite parent and term references.
2. WHEN `-dry-run` is set (the default), THEN the system SHALL write nothing and print a report of what would be created.
3. IF an item has the same `guid` or the same type and slug as an existing row, THEN the system SHALL skip it and report it.
4. The system SHALL pass post content, excerpt and title through the M10a tier-B policy at the author's capability.
5. Attachment files SHALL be fetched only when `-fetch-attachments` is set, with the same allow-list and size cap as the upload path.

## Out of scope

- Importers for other platforms.
- Plugin-specific data (WooCommerce, ACF) beyond raw postmeta.

## Open questions

- Which WXR version range to accept on import (1.0 to 1.2)?
