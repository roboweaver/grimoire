# Requirements Document

M40 — Block themes, theme.json and full-site editing data

## Introduction

> **Status: 📝 Planned (outline depth).** Written against `main` at `db4f34b` (M23 shipped). It needs a refinement pass before implementation, in the same way the roadmap's M9 and M10 did.

Read `theme.json`, `templates/*.html`, `parts/*.html` and patterns, and serve the `wp_template`, `wp_template_part`, `wp_global_styles` and `wp_navigation` types and REST endpoints.

**Size:** XL. **Source:** `plans/wordpress-core-parity-roadmap/remaining-work.md`, Tier 2 item 12. **Depends on:** M32 (blocks), M26 (template resolver), M24 (REST). Outline depth only.

**The gap.** Themes are Go `html/template` folders with `theme.yaml`. No `theme.json`, block templates, template parts, global styles or patterns exist, and the related post types are not registered.

**Verified against the code at that commit.**

- Verified: no `theme.json` handling and no `templates/*.html` loader in `internal/render`.

## Requirements

### Requirement 1

**User story:** As a theme author, I want a block theme to render.

#### Acceptance criteria

1. WHEN the active theme has `templates/index.html`, THEN the system SHALL render pages through block templates using the M32 block renderer, with `parts/` resolved by `core/template-part`.
2. The system SHALL convert `theme.json` `settings` and `styles` to CSS custom properties and rules and emit them in the page head.
3. WHEN a `wp_template` row exists in the database for the same slug, THEN the database row SHALL win over the file, as WordPress does.

### Requirement 2

**User story:** As an editor client, I want the template REST endpoints.

#### Acceptance criteria

1. The system SHALL expose `/templates`, `/template-parts`, `/global-styles` and `/navigation` with the WordPress shapes and `edit_theme_options` gating.

## Out of scope

- The Site Editor UI (Tier 3 Gutenberg embed).
- Theme directory and installation.

## Open questions

- Do existing block themes need to run unmodified? If not, this milestone may be dropped.
