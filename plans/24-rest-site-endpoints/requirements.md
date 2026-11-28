# Requirements Document

M24 — REST site and editor-boot endpoints

## Introduction

> **Status: 📝 Planned (outline depth).** Written against `main` at `db4f34b` (M23 shipped). It needs a refinement pass before implementation, in the same way the roadmap's M9 and M10 did.

Add the read-mostly `wp/v2` endpoints that WordPress clients call on start-up: `types`, `taxonomies`, `statuses`, `settings` (GET and PUT) and `search`, and confirm `users/me`.

**Size:** M. **Source:** `plans/wordpress-core-parity-roadmap/remaining-work.md`, Tier 1 item 1. **Depends on:** None. Reads `internal/registry` and the options repository.

**The gap.** `docs/compatibility.md` says `/wp/v2/types` and `/wp/v2/taxonomies` are not implemented, and the namespace router registers only posts, pages, media, users, application passwords, comments, terms and registered custom types (`internal/web/rest_router.go`). Third-party REST clients and the Gutenberg editor read `types`, `taxonomies`, `settings` and `users/me` before anything else.

**Verified against the code at that commit.**

- `users/me` exists as a route group (`rest_apppasswords.go` registers `users/me/application-passwords`); a plain `GET /users/me` is not confirmed and is the first task to check.
- No `search`, `statuses`, `settings`, `types` or `taxonomies` handler exists under `internal/web`.

## Requirements

### Requirement 1

**User story:** As a REST client, I want `GET /wp-json/wp/v2/types` and `/types/{type}`, so that I can discover which post types the site serves.

#### Acceptance criteria

1. WHEN a client requests `/types`, THEN the system SHALL return one entry per post type in `internal/registry`, keyed by type name, with `name`, `slug`, `rest_base`, `hierarchical`, `supports` and `taxonomies`.
2. WHEN the caller lacks `edit_posts`, THEN the system SHALL return only types with `show_in_rest` and omit edit-context fields, as WordPress does.
3. IF the type does not exist, THEN the system SHALL return `404 rest_type_invalid`.

### Requirement 2

**User story:** As a REST client, I want `/taxonomies` and `/statuses`, so that I can build term and status pickers.

#### Acceptance criteria

1. WHEN a client requests `/taxonomies`, THEN the system SHALL return one entry per registered taxonomy, keyed by name, with `rest_base`, `hierarchical` and `types`.
2. WHEN a client requests `/statuses`, THEN the system SHALL return the core statuses (`publish`, `future`, `draft`, `pending`, `private`, `trash`), filtered to public ones for callers without `edit_posts`.

### Requirement 3

**User story:** As an administrator, I want `GET` and `PUT/PATCH /settings`, so that site options can be read and changed over REST.

#### Acceptance criteria

1. The system SHALL expose the WordPress settings allow-list (`title`, `description`, `url`, `email`, `timezone`, `date_format`, `time_format`, `start_of_week`, `language`, `use_smilies`, `default_category`, `default_post_format`, `posts_per_page`, `show_on_front`, `page_on_front`, `page_for_posts`, `default_ping_status`, `default_comment_status`) and no other option.
2. WHEN a caller without `manage_options` requests `/settings`, THEN the system SHALL return `401` or `403` as WordPress does.
3. WHEN a `PUT` or `PATCH` changes a setting, THEN the system SHALL sanitize the value, write the `options` row in the form WordPress stores it, and return the full settings object.
4. IF a value fails validation, THEN the system SHALL return `400 rest_invalid_param` and write nothing.

### Requirement 4

**User story:** As a REST client, I want `GET /search`, so that I can find posts, terms and post formats by keyword.

#### Acceptance criteria

1. WHEN a client requests `/search?search=term`, THEN the system SHALL return published matches across the registered post types with `id`, `title`, `url`, `type` and `subtype`, with `X-WP-Total` and `X-WP-TotalPages` headers.
2. The system SHALL NOT return private, draft or password-protected rows to a caller without the matching capability.

## Out of scope

- `block-types`, `blocks`, `themes`, `plugins`, `menus`, `widgets` and other namespaces (see M32 and M40).
- `OPTIONS` schema fidelity beyond what the new routes need.

## Open questions

- Does `?_fields` and `?context=edit` filtering already apply generically to new routes? Confirm in `rest_envelope.go` before writing handlers.
