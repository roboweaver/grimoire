# Requirements Document

M26 — Front-end search, template hierarchy, password protection and sticky posts

## Introduction

> **Status: 📝 Planned (outline depth).** Written against `main` at `db4f34b` (M23 shipped). It needs a refinement pass before implementation, in the same way the roadmap's M9 and M10 did.

Serve `/?s=`, add the missing WordPress template candidates (`single-{type}`, `page-{slug}`, `front-page`, `home`, `404`, `search`, `category-{slug}`, `_wp_page_template`), gate password-protected posts, and float sticky posts on the home page.

**Size:** M. **Source:** `plans/wordpress-core-parity-roadmap/remaining-work.md`, Tier 1 items 5 and 6, plus a verified gap. **Depends on:** M24 if the keyword query is built there (otherwise this milestone builds it).

**The gap.** `internal/render/engine.go` resolves a fixed map (`category`, `tag`, `author`, `date`, `archive`, `login`) ending at `index`. No `/?s=` handler exists in `internal/web`. The README lists a subset of the template hierarchy as a Goal; the rest is unplanned.

**Verified against the code at that commit.**

- Verified: no code path reads `post_password` to restrict public output. `rest.go` sets only the REST `content.protected` flag. A published row with a `post_password` appears to render its full body on the public site and in REST `content.rendered`. Confirm with a test first; if confirmed, this is a privacy defect, not only a parity gap.
- Verified: no `?s=` handling anywhere under `internal/web` or `internal/routing`.
- Verified: `sticky_posts` is only edited on delete (`internal/content/writeservices.go`); no read path orders by it, so sticky posts do not float on the home page.

## Requirements

### Requirement 1

**User story:** As a visitor, I want `/?s=term` to search the site, so that I can find content.

#### Acceptance criteria

1. WHEN a request has a non-empty `s` query value on `/`, THEN the system SHALL render the `search` template with matching published rows, paginated at `/page/{n}/` with `?s=` preserved.
2. WHEN there are no matches, THEN the system SHALL render the `search` template with an empty result and status `200`.
3. The system SHALL escape the search term wherever it is echoed.

### Requirement 2

**User story:** As a theme author, I want WordPress's template candidates, so that a ported theme picks the right file.

#### Acceptance criteria

1. WHEN a single post of type `T` renders, THEN the system SHALL try `single-T`, then `single`, then `singular`, then `index`.
2. WHEN a page renders, THEN the system SHALL try the `_wp_page_template` file, `page-{slug}`, `page-{id}`, `page`, `singular`, `index`.
3. WHEN the home page renders, THEN the system SHALL try `front-page` (if `show_on_front` is `page`), `home`, then `index`.
4. WHEN a request resolves to nothing, THEN the system SHALL render the `404` template with status `404`, falling back to `index`.
5. WHEN a category or tag archive renders, THEN the system SHALL try `{kind}-{slug}`, `{kind}-{id}`, `{kind}`, `archive`, `index`.
6. The existing fixed-map behavior SHALL keep working for a theme that ships none of the new files.

### Requirement 3

**User story:** As a site owner, I want password-protected posts to stay protected.

#### Acceptance criteria

1. WHEN a post has a non-empty `post_password` and the visitor has not supplied it, THEN the system SHALL render a password form in place of the content and excerpt, and SHALL NOT include the body in REST `content.rendered` or `excerpt.rendered`.
2. WHEN the visitor posts the correct password, THEN the system SHALL set the `wp-postpass_{hash}` cookie as WordPress does and render the content.

### Requirement 4

**User story:** As a site owner, I want sticky posts first on the home page.

#### Acceptance criteria

1. WHEN the first page of the home list renders, THEN the system SHALL place published posts listed in `sticky_posts` before other posts, in date order, without duplicating them, and SHALL NOT apply this to later pages, archives or search.

## Out of scope

- Block theme templates (M40).
- Child themes. Decide in this milestone's design whether to add them; the default is no.

## Open questions

- Child themes (`Template:` header in `theme.yaml`): include here or defer?
