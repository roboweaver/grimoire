# M28 — Feeds, sitemaps and robots.txt: Design

## Overview

Serve RSS 2.0 and Atom feeds for the site, categories, tags, authors, search and comments, plus `robots.txt` and `wp-sitemap.xml`.

**Size:** M. **Dependencies:** M27 (canonical URL for each feed item) is helpful but not required.

## Approach

- New package `internal/feed` renders XML with `encoding/xml`; `internal/web` adds the routes before the `/{slug}` wildcard and after reserved words.
- Feed content uses the same `the_content` pipeline as REST `content.rendered` so shortcodes (M29) and blocks (M32) apply later without a feed change.
- Remove `feed` from the reserved-words list only after the route exists, and keep it reserved for posts.
- Registered custom post types with `has_archive` get `/{type}/feed/`; this closes the custom-type feed gap in the project's known list.

## Testing strategy

- Handler, service and contract tests follow the existing patterns in the packages named above. Storage changes run the cross-vendor suite on SQLite, and on throwaway MySQL 8.0 and PostgreSQL 16 containers before merge.
- Behavior that mirrors WordPress is checked against captured, privacy-redacted WordPress output, not against memory of WordPress.
- Documentation (`docs/compatibility.md`, README, this folder's parent roadmap) is updated in the same pull request as the behavior it describes.

## Constraints

- No PHP, no cgo, no new dependency unless the design above names it and the task list records the decision.
- Every storage change is additive: no destructive schema change to a WordPress-owned table.
- Write paths pass content through the M10a policy and honor the capability model.
