# Requirements Document

M32 — Block parser and server-side block rendering

## Introduction

> **Status: 📝 Planned (outline depth).** Written against `main` at `db4f34b` (M23 shipped). It needs a refinement pass before implementation, in the same way the roadmap's M9 and M10 did.

Parse block markup, render core static and dynamic blocks on the server, and add the REST `blocks`, `block-types` and `block-renderer` endpoints.

**Size:** L. **Source:** `plans/wordpress-core-parity-roadmap/remaining-work.md`, Tier 2 item 11. **Depends on:** M29 (shortcodes), M24 (REST types).

**The gap.** Block markup is stored verbatim; `content.rendered` only strips `<!-- wp:* -->` delimiters (M10.D). There is no block parser, no dynamic block rendering and no block registry. `wp_block` is a reserved name only.

**Verified against the code at that commit.**

- Verified: no block parser under `internal/`; `internal/content/rest.go` removes block comments by pattern.

## Requirements

### Requirement 1

**User story:** As a reader, I want dynamic blocks to render on the public site and in REST.

#### Acceptance criteria

1. The system SHALL parse post content into a block tree with the WordPress delimiter grammar, including nested and self-closing blocks and freeform HTML.
2. WHEN a block has a registered server renderer, THEN the system SHALL render it; otherwise the system SHALL output the saved inner HTML.
3. The system SHALL provide renderers for `core/latest-posts`, `core/archives`, `core/categories`, `core/tag-cloud`, `core/search`, `core/site-title`, `core/post-title`, `core/post-content`, `core/query`, `core/navigation`, `core/shortcode`.
4. WHEN a block name is unknown, THEN the system SHALL keep its saved HTML and SHALL NOT fail the request.

### Requirement 2

**User story:** As an editor client, I want block REST endpoints.

#### Acceptance criteria

1. WHEN a client requests `/block-types`, THEN the system SHALL return the registered block types with `name`, `attributes`, `supports` and `category`.
2. WHEN a client requests `/block-renderer/{name}?context=edit&attributes=...`, THEN the system SHALL return the rendered HTML.
3. WHEN a client requests `/blocks`, THEN the system SHALL list reusable blocks (`wp_block` rows); create and update follow M17's registered-type rules.

## Out of scope

- Block editor JavaScript (Tier 3 Gutenberg embed).
- Block patterns and the pattern directory (M40).

## Open questions

- Which core blocks count as in scope for 'compatible'? The list above is a proposal.
