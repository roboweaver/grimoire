# Requirements Document

M28 — Feeds, sitemaps and robots.txt

## Introduction

> **Status: 📝 Planned (outline depth).** Written against `main` at `db4f34b` (M23 shipped). It needs a refinement pass before implementation, in the same way the roadmap's M9 and M10 did.

Serve RSS 2.0 and Atom feeds for the site, categories, tags, authors, search and comments, plus `robots.txt` and `wp-sitemap.xml`.

**Size:** M. **Source:** `plans/wordpress-core-parity-roadmap/remaining-work.md`, Tier 1 item 4. **Depends on:** M27 (canonical URL for each feed item) is helpful but not required.

**The gap.** `feed` is only a reserved word (`internal/registry/reserved.go`). There is no feed handler, no `robots.txt` route and no sitemap.

**Verified against the code at that commit.**

- Verified: no RSS, Atom or sitemap code in `cmd/` or `internal/`.

## Requirements

### Requirement 1

**User story:** As a feed reader user, I want `/feed/` and its variants.

#### Acceptance criteria

1. WHEN a client requests `/feed/` or `/feed/rss2/`, THEN the system SHALL return RSS 2.0 with the newest `posts_per_rss` published posts and `Content-Type: application/rss+xml`.
2. WHEN a client requests `/feed/atom/`, THEN the system SHALL return Atom 1.0.
3. WHEN a client requests a category, tag, author or search feed (`/category/{path}/feed/`, `/tag/{slug}/feed/`, `/author/{name}/feed/`, `/?s=x&feed=rss2`), THEN the system SHALL return only matching posts.
4. WHEN a client requests `/comments/feed/` or `/{post}/feed/`, THEN the system SHALL return approved comments.
5. The system SHALL honor `If-None-Match` and `If-Modified-Since` and emit `Last-Modified` and `ETag`.
6. The system SHALL NOT include password-protected bodies or non-published rows.

### Requirement 2

**User story:** As a search engine, I want `robots.txt` and a sitemap.

#### Acceptance criteria

1. WHEN a client requests `/robots.txt`, THEN the system SHALL return the WordPress default rules and a `Sitemap:` line, and `Disallow: /` when `blog_public` is `0`.
2. WHEN a client requests `/wp-sitemap.xml`, THEN the system SHALL return a sitemap index with `posts`, `pages`, `taxonomies` and `users` sub-sitemaps, 2000 URLs at most per file.

## Out of scope

- Podcast and media enclosures beyond the core `enclosure` meta.
- Per-sitemap filtering hooks.

## Open questions

- None recorded.
