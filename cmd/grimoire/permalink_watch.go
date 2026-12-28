package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/roboweaver/grimoire/internal/config"
	"github.com/roboweaver/grimoire/internal/content"
	"github.com/roboweaver/grimoire/internal/registry"
	"github.com/roboweaver/grimoire/internal/routing"
	"github.com/roboweaver/grimoire/internal/web"
)

// permalinkKey is the three option values a Structure is derived from, as read.
type permalinkKey struct{ structure, categoryBase, tagBase string }

// readPermalinkKey reads the three permalink options through opts. Any read
// error is returned: a failed read must not be taken as "plain permalinks".
func readPermalinkKey(ctx context.Context, opts *content.OptionService) (permalinkKey, error) {
	var k permalinkKey
	var err error
	if k.structure, err = opts.GetErr(ctx, content.OptionPermalinkStructure); err != nil {
		return permalinkKey{}, err
	}
	if k.categoryBase, err = opts.GetErr(ctx, content.OptionCategoryBase); err != nil {
		return permalinkKey{}, err
	}
	if k.tagBase, err = opts.GetErr(ctx, content.OptionTagBase); err != nil {
		return permalinkKey{}, err
	}
	return k, nil
}

// permalinkWatcher applies a changed permalink_structure, category_base or
// tag_base to the running server (M27 PR 3). It rebuilds only the Server's
// Structure (Server.Rebuilt) and swaps the new handler into the Reloadable;
// services, sessions and the scheduler are untouched.
//
// Check is not safe for concurrent use. Run is the only concurrent-path caller;
// tests call Check directly.
type permalinkWatcher struct {
	opts    *content.OptionService
	cfg     config.Config
	reg     *registry.Registry
	srv     *web.Server // the server the current handler was built from
	rel     *web.Reloadable
	log     *slog.Logger
	applied permalinkKey  // the key of the current handler
	failed  *permalinkKey // the last key that was refused, so a bad value is logged once
	st      routing.Structure
}

// newPermalinkWatcher watches the options behind deps' server. srv is the
// Server rel's current handler was built from, and applied is the key read
// immediately before deps.Permalinks was resolved from it.
func newPermalinkWatcher(deps serverDeps, srv *web.Server, rel *web.Reloadable, applied permalinkKey) *permalinkWatcher {
	return &permalinkWatcher{
		opts:    content.NewOptionService(deps.Repos.Options),
		cfg:     deps.Config,
		reg:     deps.Registry,
		srv:     srv,
		rel:     rel,
		log:     deps.Log,
		applied: applied,
		st:      deps.Permalinks,
	}
}

// Check polls the options once and applies a change. A value grimoire cannot
// serve is refused: the previous handler keeps serving, one ERROR is logged,
// and the same bad value is not logged again.
func (w *permalinkWatcher) Check(ctx context.Context) error {
	key, err := readPermalinkKey(ctx, w.opts)
	if err != nil {
		w.log.Warn("permalink reload: reading options failed; keeping the current permalinks", "err", err)
		return err
	}
	if key == w.applied || (w.failed != nil && key == *w.failed) {
		return nil
	}
	st, h, err := w.build(key)
	if err != nil {
		w.failed = &key
		w.log.Error("permalink reload refused; still serving the previous permalink structure",
			"structure", key.structure,
			"category_base", key.categoryBase,
			"tag_base", key.tagBase,
			"err", err,
		)
		return nil
	}
	w.rel.Swap(h)
	w.srv = w.srv.Rebuilt(st)
	old := w.st
	w.st, w.applied, w.failed = st, key, nil
	w.log.Info("permalink reload: applied the new structure",
		"old_structure", old.Raw,
		"new_structure", st.Raw,
		"old_category_base", old.CategoryBase,
		"new_category_base", st.CategoryBase,
		"old_tag_base", old.TagBase,
		"new_tag_base", st.TagBase,
		"trailing_slash", st.TrailingSlash,
	)
	logPermalinkNotes(w.log, st)
	return nil
}

// build validates key and returns the Structure and the handler for it. It
// mirrors what startup does, except that an unsupported structure is an error
// here rather than a flat fallback, and the admin mount is checked against the
// new front exactly as buildServer checks it.
func (w *permalinkWatcher) build(key permalinkKey) (routing.Structure, http.Handler, error) {
	st, err := routing.Parse(key.structure, key.categoryBase, key.tagBase)
	if err != nil {
		return routing.Structure{}, nil, err
	}
	// Validates the configured content types against the new structure. The
	// registry the server holds is unchanged: its routes do not depend on the
	// structure, so the result is discarded.
	if _, err := registry.Build(w.cfg.Content, st); err != nil {
		return routing.Structure{}, nil, err
	}
	types, taxes := w.reg.Routes()
	st = st.WithCustomTypes(types, taxes)
	if w.cfg.Admin.Path != "" {
		if err := checkAdminPath(w.cfg.Admin.Path, st, types, taxes); err != nil {
			return routing.Structure{}, nil, err
		}
	}
	h, err := safeRoutes(w.srv.Rebuilt(st))
	if err != nil {
		return routing.Structure{}, nil, err
	}
	return st, h, nil
}

// safeRoutes calls next.Routes and turns a panic (a missing dependency for the
// new structure) into an error, so a reload cannot take the process down.
func safeRoutes(next *web.Server) (h http.Handler, err error) {
	defer func() {
		if r := recover(); r != nil {
			h, err = nil, fmt.Errorf("building routes: %v", r)
		}
	}()
	return next.Routes(), nil
}

// Run checks on every tick of every, and on every value received from hup,
// until ctx is done. every <= 0 creates no ticker, so only hup triggers a check.
func (w *permalinkWatcher) Run(ctx context.Context, every time.Duration, hup <-chan os.Signal) {
	var tick <-chan time.Time
	if every > 0 {
		t := time.NewTicker(every)
		defer t.Stop()
		tick = t.C
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick:
		case <-hup:
			w.log.Info("permalink reload: SIGHUP received")
		}
		_ = w.Check(ctx)
	}
}
