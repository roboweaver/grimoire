# Implementation Plan: M28 — Feeds, sitemaps and robots.txt

## Overview

> **Serve RSS 2.0 and Atom feeds for the site, categories, tags, authors, search and comments, plus `robots.txt` and `wp-sitemap.xml`.**
>
> Size M. Outline-depth plan: each task has one acceptance check, and the milestone is refined into bite-sized tasks before work starts.
>
> **Standing gate.** After every phase: `gofmt -l .` is empty, and `go vet ./...`, `go build ./...` and `go test ./...` pass. `TestBuiltinGolden` runs in every gate; a failure there is a stop, not an `-update`, unless the milestone changes that response on purpose and says so.

## Tasks

- [ ] 1. Write XML golden tests from a captured WordPress RSS2 and Atom feed (privacy-redacted).
  - **Acceptance:** Goldens fail before implementation.
- [ ] 2. Implement the site RSS2 and Atom feeds with conditional GET.
  - **Acceptance:** Feed validates with an XML parser; conditional requests return `304`.
- [ ] 3. Implement category, tag, author, search, comment and custom-type feeds.
  - **Acceptance:** Each returns only matching rows.
- [ ] 4. Implement `robots.txt` honoring `blog_public`.
  - **Acceptance:** Both option values tested.
- [ ] 5. Implement `wp-sitemap.xml` index and sub-sitemaps with paging.
  - **Acceptance:** A 2001-row fixture splits into two files.
- [ ] 6. Update docs and the reserved-word comment.
  - **Acceptance:** `docs/compatibility.md` lists feeds as shipped.
- [ ] 7. Final gate: run the standing gate and, for storage changes, the cross-vendor suite on MySQL and PostgreSQL.
  - **Acceptance:** all green; results recorded in the pull request.
