# Requirements Document

M38 — Admin settings, users and profile screens

## Introduction

> **Status: 📝 Planned (outline depth).** Written against `main` at `db4f34b` (M23 shipped). It needs a refinement pass before implementation, in the same way the roadmap's M9 and M10 did.

Add settings screens (General, Reading, Discussion, Permalinks, Media), user list and edit, profile, and taxonomy management to the Spectrum admin.

**Size:** L. **Source:** `plans/wordpress-core-parity-roadmap/remaining-work.md`, Tier 2 item 14. **Depends on:** M24 (settings endpoints), M35 (auth flows).

**The gap.** The admin SPA has Dashboard, Posts, Pages, Comments, Media and Menus only. No settings, users, profile, taxonomy-management, import/export or themes screens exist.

**Verified against the code at that commit.**

- Verified: `web/admin/src/App.tsx` routes are `/`, `posts`, `pages`, `comments`, `media`, `menus`. There is no users view; user management is available only over REST and `createadmin`.
- Verified: nav menu location handling is partial. `NavMenuRepo.MenuByLocation` reads `nav_menu_locations` from `theme_mods_{theme}`, but the render path asks only for the location `primary` (`internal/web/handlers.go`). Other locations a theme declares are not rendered and the admin cannot assign locations.

## Requirements

### Requirement 1

**User story:** As an administrator, I want settings screens.

#### Acceptance criteria

1. The admin SHALL provide General, Reading, Discussion, Media and Permalinks screens that read and write through the M24 `settings` endpoint and `manage_options` capability.
2. WHEN the permalink structure is saved, THEN the screen SHALL show the canonical example URL and a warning for unsupported structures.

### Requirement 2

**User story:** As an administrator, I want to manage users.

#### Acceptance criteria

1. The admin SHALL list users with role filter and search, create, edit (name, email, role, password) and delete with `reassign`, over the M10.C/M11 REST endpoints, gated on the matching capabilities.
2. Every user may edit their own profile and application passwords.

### Requirement 3

**User story:** As an editor, I want to manage categories, tags and menu locations.

#### Acceptance criteria

1. The admin SHALL provide term list, create, edit, re-parent and delete for registered taxonomies, and a menu location picker backed by `nav_menu_locations`, with the theme declaring its locations in `theme.yaml`.

## Out of scope

- Themes and plugins screens.
- Customizer.
- Dashboard widgets.
- Import/export screens (follow M31).

## Open questions

- None recorded.
