package main

// podman_updraft.go — keep the local stack from writing to production storage.
//
// A local WordPress loaded from a production database dump carries prod's
// UpdraftPlus settings (option updraft_s3: prod bucket path and an access key)
// and its backup schedule. A local site armed that way uploads backups into the
// prod bucket. This step installs a pinned, SHA-512-verified wp-cli in the
// WordPress container and neutralises UpdraftPlus. It mirrors the accuweaverllc
// local stack (commit 817e28d) and the non-prod CloudFormation build (e4153c1).
//
// Why wp-cli is installed in the WordPress container rather than run from a
// one-off wordpress:cli container: the stack is built from plain `podman run`
// argv with no compose layer, so a second container would need the pod's
// network, the wp-content volume, the DB secret and a matching UID, all
// duplicated here and kept in step with the WordPress container. `podman exec`
// reuses the exact environment WordPress runs with (wp-config.php, DB host,
// user). The cost is one pinned, SHA-512-verified download from GitHub at `up`
// time, and the phar lives in the container's writable layer, so `up` re-checks
// for it and reinstalls it after the container is recreated.
//
// grimoire-cli has no database import or restore command, so the step runs as
// part of `up`, after WordPress is up and before the stack is reported up. It is
// idempotent. Log lines name options and hooks only, never values or keys.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

// neutraliseUpdraft installs wp-cli (if missing) and disables UpdraftPlus remote
// storage and schedules. Any failure is returned, so `up` fails rather than
// report a stack whose remote storage may still be armed.
func neutraliseUpdraft(ctx context.Context, r Runner, w io.Writer, cfg podmanConfig, opts upOptions) error {
	fmt.Fprintln(w, "Neutralising UpdraftPlus remote storage (local must never write to prod)...")

	if !resourceExists(ctx, r, cfg.wpCLIPresentArgv()) {
		fmt.Fprintf(w, "  installing wp-cli %s (sha512 verified)...\n", wpCLIVersion)
		if err := r.Run(ctx, "podman", cfg.wpCLIInstallArgv()...); err != nil {
			return fmt.Errorf("install wp-cli in %s (download or SHA-512 check failed): %w", cfg.WebCtr, err)
		}
	}

	if err := waitForWordPress(ctx, r, cfg, opts, w); err != nil {
		return err
	}

	if !resourceExists(ctx, r, cfg.wpInstalledArgv()) {
		fmt.Fprintln(w, "  WordPress is not installed yet (no site data); nothing to neutralise.")
		return nil
	}

	// Only touch updraft_service when UpdraftPlus left settings behind, so a site
	// without the plugin gets no stray option.
	hasService, err := optionPresent(ctx, r, cfg, "updraft_service")
	if err != nil {
		return err
	}
	hasS3, err := optionPresent(ctx, r, cfg, "updraft_s3")
	if err != nil {
		return err
	}
	if hasService || hasS3 {
		if _, err := r.Capture(ctx, "podman", cfg.wpOptionUpdateArgv("updraft_service", "none")...); err != nil {
			return fmt.Errorf("set option updraft_service=none: %w", err)
		}
		fmt.Fprintln(w, "  set option updraft_service to none")
	}
	if hasS3 {
		if _, err := r.Capture(ctx, "podman", cfg.wpOptionDeleteArgv("updraft_s3")...); err != nil {
			return fmt.Errorf("delete option updraft_s3: %w", err)
		}
		fmt.Fprintln(w, "  deleted option updraft_s3")
	}

	out, err := r.Capture(ctx, "podman", cfg.wpCronHooksArgv()...)
	if err != nil {
		return fmt.Errorf("list wp-cron events: %w", err)
	}
	for _, hook := range updraftHooks(out) {
		if _, err := r.Capture(ctx, "podman", cfg.wpCronDeleteArgv(hook)...); err != nil {
			return fmt.Errorf("unschedule cron hook %s: %w", hook, err)
		}
		fmt.Fprintf(w, "  unscheduled cron hook %s\n", hook)
	}

	// Verify: the S3 settings must be gone and no updraft_* event may remain.
	stillThere, err := optionPresent(ctx, r, cfg, "updraft_s3")
	if err != nil {
		return err
	}
	if stillThere {
		return fmt.Errorf("option updraft_s3 is still present after neutralising")
	}
	out, err = r.Capture(ctx, "podman", cfg.wpCronHooksArgv()...)
	if err != nil {
		return fmt.Errorf("re-list wp-cron events: %w", err)
	}
	if left := updraftHooks(out); len(left) > 0 {
		return fmt.Errorf("cron hooks still scheduled after neutralising: %s", strings.Join(left, ", "))
	}
	fmt.Fprintln(w, "  UpdraftPlus neutralised.")
	return nil
}

// optionPresent reports whether a WordPress option exists. `wp option get` exits
// 1 when the option is missing; any other failure (exec error, PHP or database
// error, exit 255) is returned as an error so a broken check can never be read
// as "absent". The output is discarded because it can hold keys.
func optionPresent(ctx context.Context, r Runner, cfg podmanConfig, name string) (bool, error) {
	_, err := r.Capture(ctx, "podman", cfg.wpOptionGetArgv(name)...)
	if err == nil {
		return true, nil
	}
	var ec interface{ ExitCode() int }
	if errors.As(err, &ec) && ec.ExitCode() == 1 {
		return false, nil
	}
	return false, fmt.Errorf("check option %s: %w", name, err)
}

// updraftHooks returns the distinct updraft_* hook names in the CSV output of
// `wp cron event list --fields=hook --format=csv` (header line included).
func updraftHooks(csv string) []string {
	seen := map[string]bool{}
	var hooks []string
	for _, line := range strings.Split(csv, "\n") {
		h := strings.Trim(strings.TrimSpace(line), `"`)
		if strings.HasPrefix(h, "updraft_") && !strings.ContainsAny(h, " ,") && !seen[h] {
			seen[h] = true
			hooks = append(hooks, h)
		}
	}
	return hooks
}

// waitForWordPress polls until wp-cli can load WordPress and reach the
// database (the entrypoint has written wp-config.php), or the budget runs out.
func waitForWordPress(ctx context.Context, r Runner, cfg podmanConfig, opts upOptions, w io.Writer) error {
	deadline := time.Now().Add(opts.healthLimit)
	for {
		if resourceExists(ctx, r, cfg.wpDBReadyArgv()) {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("WordPress in %s was not ready for wp-cli within %s; "+
				"inspect it with: podman logs %s", cfg.WebCtr, opts.healthLimit, cfg.WebCtr)
		}
		fmt.Fprintf(w, "  %s not ready for wp-cli, waiting...\n", cfg.WebCtr)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(opts.pollEvery):
		}
	}
}
