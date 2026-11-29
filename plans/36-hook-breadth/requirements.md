# Requirements Document

M36 — Hook breadth in pkg/extensions

## Introduction

> **Status: 📝 Planned (outline depth).** Written against `main` at `db4f34b` (M23 shipped). It needs a refinement pass before implementation, in the same way the roadmap's M9 and M10 did.

Add priorities and removal to the hook registry and a documented set of named hooks matching the most-used WordPress hooks.

**Size:** L. **Source:** `plans/wordpress-core-parity-roadmap/remaining-work.md`, Tier 2 item 18, plus known gap 4. **Depends on:** M25 (write paths) and M34 (cron) are consumers.

**The gap.** `pkg/extensions/registry.go` has `RegisterAction`, `RegisterFilter[T]`, `DoAction`, `ApplyFilters[T]`, with no priority and no removal. Only four hook names are called: `rest.pre_dispatch`, `rest.response`, `render.post_html`, `comment.submitted`.

**Verified against the code at that commit.**

- Verified: the four hook names above are the only ones fired in non-test code.

## Requirements

### Requirement 1

**User story:** As a Go plugin author, I want WordPress-style ordering.

#### Acceptance criteria

1. WHEN several callbacks are registered for a hook, THEN the system SHALL run them in ascending priority, and in registration order within one priority.
2. The system SHALL provide `RemoveAction` and `RemoveFilter` that match by hook, priority and registration handle.

### Requirement 2

**User story:** As a Go plugin author, I want the common hooks.

#### Acceptance criteria

1. The system SHALL fire, at the same points WordPress does: `the_content`, `the_title`, `the_excerpt`, `pre_get_posts` (as a query-args filter), `save_post`, `transition_post_status`, `wp_insert_comment`, `comment_post`, `delete_post`, `wp_trash_post`, `user_register`, `wp_login`, `template_redirect`, `init`.
2. Each hook SHALL have a typed payload documented in `docs/extensions.md`.
3. A callback that panics SHALL NOT fail the request; the system SHALL log it and continue.

## Out of scope

- Dynamic loading of plugins.
- Reproducing every WordPress hook.

## Open questions

- Is a documented plugin API a goal at all? Ties to the 'what does compatible mean' decision.
