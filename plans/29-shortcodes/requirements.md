# Requirements Document

M29 — Shortcodes

## Introduction

> **Status: 📝 Planned (outline depth).** Written against `main` at `db4f34b` (M23 shipped). It needs a refinement pass before implementation, in the same way the roadmap's M9 and M10 did.

Parse `[shortcode]` syntax in post content and apply a compiled Go registry with the core shortcodes `gallery`, `caption`, `audio`, `video` and `embed`.

**Size:** M. **Source:** `plans/wordpress-core-parity-roadmap/remaining-work.md`, Tier 1 item 7. **Depends on:** None. M32 builds on it.

**The gap.** `shortcode` appears only in `internal/content/excerpt.go` as a note that excerpts strip them. Stored content that uses `[gallery]` or `[caption]` renders as literal text.

**Verified against the code at that commit.**

- Verified: no shortcode parser or registry exists. The sanitizer and block-comment stripping do not touch bracket syntax.

## Requirements

### Requirement 1

**User story:** As a reader, I want `[caption]` and `[gallery]` to render as they do in WordPress.

#### Acceptance criteria

1. WHEN rendered content contains a registered shortcode, THEN the system SHALL replace it with the handler output, using WordPress's attribute grammar (quoted, unquoted, positional) and enclosing form.
2. WHEN a shortcode is not registered, THEN the system SHALL leave the text unchanged.
3. WHEN a shortcode appears inside HTML attribute values or `<script>` and `<style>`, THEN the system SHALL NOT expand it.
4. The system SHALL escape handler output according to the context in which the shortcode appears.

### Requirement 2

**User story:** As a Go plugin author, I want to register a shortcode.

#### Acceptance criteria

1. The system SHALL expose `pkg/extensions` registration of a typed handler `func(attrs map[string]string, content string) string` by tag name, compile-time only.
2. Registering a name twice SHALL return an error.

## Out of scope

- Shortcodes in widgets and comments.
- `wp_audio_shortcode` player scripts.

## Open questions

- Outbound oEmbed fetching: allowed, allow-listed, or never? It adds a server-side request path.
