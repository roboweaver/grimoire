package e2e_test

import (
	"errors"
	"os"
	"regexp"
	"testing"

	"github.com/roboweaver/grimoire/internal/auth"
	"github.com/roboweaver/grimoire/internal/config"
	"github.com/roboweaver/grimoire/internal/content"
	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/roboweaver/grimoire/internal/storage"
)

// TestM24SettingsRealDB is a READ-ONLY check of GET /wp/v2/settings against a
// real WordPress database (M24 task 9.5b). It uses the same
// GRIMOIRE_TEST_WP_DSN and GRIMOIRE_TEST_WP_PREFIX as the other real-database
// checks and skips without the DSN.
//
// It calls SettingsService.Get as an administrator and requires no error and
// each value to be nil or of its setting's type. It logs the stored form of
// the options whose representation the design table asserts, so the "Stored
// form" column can be confirmed against WordPress. Only SELECT statements run.
func TestM24SettingsRealDB(t *testing.T) {
	dsn := os.Getenv(realWPEnvDSN)
	if dsn == "" {
		t.Skipf("set %s to run the real WordPress settings check", realWPEnvDSN)
	}
	prefix := os.Getenv(realWPEnvPrefix)
	if prefix == "" {
		prefix = realWPDefaultPrefix
	}
	if !regexp.MustCompile(`^[A-Za-z0-9_]+$`).MatchString(prefix) {
		t.Fatalf("%s=%q is not a plain table prefix", realWPEnvPrefix, prefix)
	}
	repos, err := storage.New(config.DatabaseConfig{Vendor: "mysql", DSN: dsn, TablePrefix: prefix})
	if err != nil {
		t.Fatalf("storage.New: %v", err)
	}
	t.Cleanup(func() { repos.Close() })

	svc := content.NewSettingsService(repos.Options, repos.OptionWriter)
	got, err := svc.Get(t.Context(), auth.NewPrincipal(1, "admin", []string{auth.RoleAdministrator}))
	if err != nil {
		t.Fatalf("SettingsService.Get: %v", err)
	}
	if len(got) != 20 {
		t.Errorf("Get returned %d keys, want 20", len(got))
	}
	types := map[string]string{
		"title": "string", "description": "string", "url": "string", "email": "string", "timezone": "string",
		"date_format": "string", "time_format": "string", "start_of_week": "int64", "language": "string",
		"use_smilies": "bool", "default_category": "int64", "default_post_format": "string",
		"posts_per_page": "int64", "show_on_front": "string", "page_on_front": "int64", "page_for_posts": "int64",
		"default_ping_status": "string", "default_comment_status": "string", "site_logo": "int64", "site_icon": "int64",
	}
	for name, want := range types {
		v, ok := got[name]
		if !ok {
			t.Errorf("%s missing from the settings object", name)
			continue
		}
		var have string
		switch v.(type) {
		case nil:
			continue
		case string:
			have = "string"
		case int64:
			have = "int64"
		case bool:
			have = "bool"
		default:
			have = "other"
		}
		if have != want {
			t.Errorf("%s = %#v, want nil or %s", name, v, want)
		}
	}
	for _, opt := range []string{"use_smilies", "default_comment_status", "blogname", "timezone_string", "WPLANG", "default_post_format", "site_logo"} {
		v, err := repos.Options.Get(t.Context(), opt)
		switch {
		case errors.Is(err, domain.ErrNotFound):
			t.Logf("stored %s: (no row)", opt)
		case err != nil:
			t.Errorf("read %s: %v", opt, err)
		default:
			t.Logf("stored %s: %q", opt, v)
		}
	}
}
