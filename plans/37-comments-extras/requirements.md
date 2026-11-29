# Requirements Document

M37 — Comment extras: avatars, trash view, discussion options, pingbacks

## Introduction

> **Status: 📝 Planned (outline depth).** Written against `main` at `db4f34b` (M23 shipped). It needs a refinement pass before implementation, in the same way the roadmap's M9 and M10 did.

Add avatars, the admin comment Trash view, `comment_moderation` and disallowed-word handling, flood control and optional pingback and trackback receipt.

**Size:** M. **Source:** `plans/wordpress-core-parity-roadmap/remaining-work.md`, Tier 2 item 19. **Depends on:** M25 (comment trash rows).

**The gap.** Comments support public submit, moderation and threaded render. Missing: Gravatar avatars, comment Trash view, discussion options (`comment_moderation`, `disallowed_keys`, `comment_max_links`), flood control, pingbacks and trackbacks.

**Verified against the code at that commit.**

- Verified: no avatar, Gravatar or flood-control code in `internal/content/comments.go` or `internal/web/comments.go`.

## Requirements

### Requirement 1

**User story:** As a reader, I want avatars beside comments.

#### Acceptance criteria

1. WHEN a theme renders a comment, THEN the system SHALL provide an avatar URL for the author email using the `avatar_default` and `avatar_rating` options, and the email hash SHALL be computed server-side so the address is not exposed.
2. WHERE `show_avatars` is `0`, the system SHALL return no avatar.

### Requirement 2

**User story:** As a moderator, I want a Trash view.

#### Acceptance criteria

1. The admin SHALL list trashed comments with Restore and Delete Permanently, and `comment_trash_days` style purge SHALL follow `content.trash_days`.

### Requirement 3

**User story:** As a site owner, I want spam controls.

#### Acceptance criteria

1. WHEN a submission contains a word from `disallowed_keys`, THEN the system SHALL mark it spam or reject it per option.
2. WHEN a submission exceeds `comment_max_links`, THEN the system SHALL hold it for moderation.
3. WHEN the same IP submits twice within the flood window, THEN the system SHALL answer `429`.
4. WHEN `comment_moderation` is `1`, THEN the system SHALL hold every comment; WHEN `comment_previously_approved` is `1`, THEN the system SHALL approve a repeat author.

### Requirement 4

**User story:** As an operator, I want to refuse pingbacks cleanly.

#### Acceptance criteria

1. WHEN `default_ping_status` is `closed` or a post's `ping_status` is `closed`, THEN the system SHALL reject pings. Receiving pingbacks stays off unless explicitly enabled.

## Out of scope

- Pingback over XML-RPC (decision item).
- Akismet-style external spam services.

## Open questions

- None recorded.
