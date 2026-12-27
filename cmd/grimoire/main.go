// Command grimoire is the public web server. It loads configuration, opens the
// configured database, wires content services and the theme render engine into
// the HTTP router, serves the site, and shuts down gracefully.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/roboweaver/grimoire/internal/auth"
	"github.com/roboweaver/grimoire/internal/config"
	"github.com/roboweaver/grimoire/internal/content"
	"github.com/roboweaver/grimoire/internal/registry"
	"github.com/roboweaver/grimoire/internal/render"
	"github.com/roboweaver/grimoire/internal/sanitize"
	"github.com/roboweaver/grimoire/internal/storage"
	"github.com/roboweaver/grimoire/internal/web"
	// Extension packages register grimoire hooks (see pkg/extensions:
	// RegisterAction/RegisterFilter) from their init() function. To compile
	// a real extension into this binary, blank-import it here, e.g.:
	//
	//	_ "your/extension/package"
	//
	// No extensions are registered by default: grimoire boots and serves
	// wp-json with zero hooks firing until one is linked in.
)

func main() {
	cfgPath := flag.String("config", "configs/grimoire.sqlite.yaml", "path to grimoire config YAML")
	themesDir := flag.String("themes", "themes", "path to the themes directory")
	flag.Parse()

	log := slog.New(slog.NewTextHandler(os.Stdout, nil))

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Error("load config", "err", err)
		os.Exit(1)
	}

	log.Info("starting grimoire",
		"addr", cfg.Server.Addr,
		"theme", cfg.Theme,
		"vendor", cfg.Database.Vendor,
		"dsn", config.RedactDSN(cfg.Database.Vendor, cfg.Database.DSN),
	)

	// Non-fatal: a fresh install may not have any uploads yet, but this
	// gives operators pointing grimoire at an existing external WordPress
	// database a clear diagnostic instead of silent 404s on every image.
	if err := config.CheckUploadsDir(cfg.Media.UploadsDir); err != nil {
		log.Warn("media uploads dir may be misconfigured", "err", err)
	}

	repos, err := storage.New(cfg.Database)
	if err != nil {
		log.Error("open storage", "err", err)
		os.Exit(1)
	}
	defer repos.Close()

	eng, err := render.Load(*themesDir, cfg.Theme)
	if err != nil {
		log.Error("load theme", "theme", cfg.Theme, "err", err)
		os.Exit(1)
	}

	sm := &auth.SessionManager{
		Users:    repos.Users,
		Meta:     repos.UserMeta,
		Sessions: repos.Sessions,
		TTL:      cfg.Session.TTL(),
		Prefix:   cfg.Database.TablePrefix,
	}

	// One Policy for the process: allow-listing HTML is not vendor-, transport-
	// or field-specific, so there is exactly one of these (Req 1.1). Shared by
	// both write services and the Server (pendingEcho + commentView backstop) so
	// a single instance governs every path.
	contentPolicy := sanitize.New()

	// The permalink structure is resolved once here, then handed to both the
	// server and the REST mapper, so the path the site serves at 200 and the
	// "link" a REST response advertises come from one parse rather than two
	// (M9a Req 1.6, 6.1).
	options := content.NewOptionService(repos.Options)
	// The watcher compares later polls with the options as they were read just
	// before the structure was resolved, so a change landing between the two
	// reads is applied on the first poll rather than missed. A read error
	// leaves the zero key; the next successful poll then rebuilds if it differs.
	startKey, err := readPermalinkKey(context.Background(), options)
	if err != nil {
		log.Warn("permalink reload: reading options at startup failed", "err", err)
	}
	permalinks := resolvePermalinks(context.Background(), options, log)

	// The registry is built here, not in config.Load: validation needs the
	// resolved category/tag bases and front, which only the Structure carries.
	reg, err := registry.Build(cfg.Content, permalinks)
	if err != nil {
		log.Error("invalid content configuration")
		for _, line := range strings.Split(err.Error(), "\n") {
			log.Error("invalid content configuration", "violation", line)
		}
		os.Exit(1)
	}
	for _, note := range reg.Notes() {
		log.Warn("content registry diagnostic", "note", note)
	}
	// Diagnostics only: buildHandler applies the routes to the Structure it
	// serves with, so this copy is never passed on (that would double-apply).
	for _, note := range permalinks.WithCustomTypes(reg.Routes()).CustomNotes() {
		log.Warn("custom route diagnostic", "note", note)
	}
	for _, pt := range reg.PostTypes() {
		n, cerr := repos.PostCounter.CountByStatus(context.Background(), pt.Name, "publish")
		if cerr != nil {
			log.Warn("count published rows for declared post type", "type", pt.Name, "err", cerr)
			continue
		}
		if n == 0 {
			log.Info("declared post type has no published rows", "type", pt.Name)
		}
	}

	deps := serverDeps{
		Registry:      reg,
		Repos:         repos,
		Config:        cfg,
		Log:           log,
		Permalinks:    permalinks,
		Sessions:      sm,
		ContentPolicy: contentPolicy,
		Engine:        eng,
		ThemesDir:     *themesDir,
	}
	webSrv, postWrite, err := buildServer(deps)
	if err != nil {
		log.Error("assemble handler", "err", err)
		os.Exit(1)
	}

	// The Reloadable lets the permalink watcher swap in a handler built for a
	// changed structure without a restart; requests in flight finish on the
	// handler they started on.
	rel := web.NewReloadable(webSrv.Routes())
	srv := &http.Server{Addr: cfg.Server.Addr, Handler: rel}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("server error", "err", err)
			stop()
		}
	}()

	// sched polls for "future" posts whose post_date has passed and
	// publishes them (Requirement 4). It shares ctx with the HTTP server
	// goroutine above, so cancelling ctx (via signal or the server error
	// path) stops both the same way -- no separate scheduler lifecycle to
	// reason about (Req 4.3).
	sched := buildScheduler(deps, postWrite)
	go sched.Run(ctx)
	// The permalink watcher re-reads permalink_structure, category_base and
	// tag_base every permalinks.reload_interval_seconds (default 60; 0 is off)
	// and on SIGHUP, and swaps in the new handler. It stops with ctx.
	reloadEvery := cfg.Permalinks.EffectiveReloadInterval()
	if reloadEvery > 0 {
		log.Info("permalink reload: polling", "every", reloadEvery.String())
	} else {
		log.Info("permalink reload: polling disabled; SIGHUP only")
	}
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	defer signal.Stop(hup)
	go newPermalinkWatcher(deps, webSrv, rel, startKey).Run(ctx, reloadEvery, hup)

	<-ctx.Done()
	log.Info("shutting down")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("graceful shutdown failed", "err", err)
		os.Exit(1)
	}
	log.Info("stopped")
}
