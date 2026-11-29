# Requirements Document

M34 — Options fidelity, transients and cron compatibility

## Introduction

> **Status: 📝 Planned (outline depth).** Written against `main` at `db4f34b` (M23 shipped). It needs a refinement pass before implementation, in the same way the roadmap's M9 and M10 did.

Handle option `autoload`, transients (`_transient_*`, `_site_transient_*`) and the `cron` option, and add a compiled-Go equivalent of `wp_schedule_event`.

**Size:** M. **Source:** `plans/wordpress-core-parity-roadmap/remaining-work.md`, Tier 2 items 15 and 16. **Depends on:** M24 (settings allow-list).

**The gap.** Options are read and written for known names only. The scheduler handles scheduled publish and trash purge. The `cron` option is ignored, so events a WordPress site scheduled are neither run nor preserved.

**Verified against the code at that commit.**

- Verified: `internal/scheduler/scheduler.go` handles `future` to `publish` and the trash purge only; no `cron` option parsing.
- Verified: no transient or `wp_cache_*` code.

## Requirements

### Requirement 1

**User story:** As an operator, I want a shared WordPress database to stay correct.

#### Acceptance criteria

1. WHEN grimoire writes an option, THEN the system SHALL preserve the row's `autoload` value and SHALL set `autoload` to `yes` or `no` for new rows per a documented table.
2. WHEN grimoire reads a transient, THEN the system SHALL treat an expired `_transient_timeout_*` as absent and SHALL delete it lazily.

### Requirement 2

**User story:** As a Go plugin author, I want to schedule a recurring event.

#### Acceptance criteria

1. The system SHALL provide `ScheduleEvent(ts, recurrence, hook, args)` and `Unschedule` in `pkg/extensions`, persisted to the `cron` option in WordPress's array shape so WordPress sees the same events.
2. WHEN an event is due, THEN the scheduler SHALL fire the registered action, reschedule it by its recurrence, and write the option back under a lock that prevents double-run across two grimoire processes.
3. WHEN the `cron` option contains events for hooks grimoire does not know, THEN the system SHALL preserve them unchanged.

## Out of scope

- `wp-cron.php` HTTP endpoint.
- Persistent external object cache drop-ins.

## Open questions

- Should grimoire run unknown hooks' events? Default is no.
