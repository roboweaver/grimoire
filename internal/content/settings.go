package content

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/roboweaver/grimoire/internal/auth"
	"github.com/roboweaver/grimoire/internal/domain"
)

// settingDef is one row of the M24 settings table: a setting exposed over
// GET and POST/PUT/PATCH /wp/v2/settings (Requirements 5-6).
type settingDef struct {
	Name    string   // REST name
	Option  string   // options.option_name
	Type    string   // "string" | "integer" | "boolean"
	Default any      // value for an absent option row; nil when WordPress has none
	Enum    []string // allowed values for a string setting, when restricted
	Format  string   // "uri" | "email" | ""

	// sanitize is the sanitize_option() port. v is the value validate
	// returned (string, int64 or bool). It returns the string to store, or
	// keep=true when the rule rejects the value and the stored one stays.
	sanitize func(v any) (out string, keep bool)
}

var openClosed = []string{"open", "closed"}

// settingDefs is the allow-list, in WordPress's handbook order. No other
// option is readable or writable through the settings route.
var settingDefs = []settingDef{
	{Name: "title", Option: "blogname", Type: "string", sanitize: sanitizeEscHTML},
	{Name: "description", Option: "blogdescription", Type: "string", sanitize: sanitizeEscHTML},
	{Name: "url", Option: "siteurl", Type: "string", Format: "uri", sanitize: func(v any) (string, bool) {
		s := v.(string)
		if !containsHTTPScheme(s) {
			return "", true
		}
		out := cleanURL(s)
		return out, out == ""
	}},
	{Name: "email", Option: "admin_email", Type: "string", Format: "email", sanitize: func(v any) (string, bool) {
		s := v.(string)
		return s, !isEmail(s)
	}},
	{Name: "timezone", Option: "timezone_string", Type: "string", sanitize: func(v any) (string, bool) {
		s := v.(string)
		return s, !validTimezone(s)
	}},
	{Name: "date_format", Option: "date_format", Type: "string", sanitize: func(v any) (string, bool) { return stripTags(v.(string)), false }},
	{Name: "time_format", Option: "time_format", Type: "string", sanitize: func(v any) (string, bool) { return stripTags(v.(string)), false }},
	{Name: "start_of_week", Option: "start_of_week", Type: "integer", sanitize: sanitizeAbsInt},
	// language: grimoire installs no language packs (M39), so any non-empty
	// value is "not an available language" and keeps the stored value.
	{Name: "language", Option: "WPLANG", Type: "string", Default: "en_US", sanitize: func(v any) (string, bool) {
		s := v.(string)
		return s, s != ""
	}},
	{Name: "use_smilies", Option: "use_smilies", Type: "boolean", Default: true, sanitize: func(v any) (string, bool) {
		if v.(bool) {
			return "1", false
		}
		return "", false
	}},
	{Name: "default_category", Option: "default_category", Type: "integer", sanitize: sanitizeAbsInt},
	{Name: "default_post_format", Option: "default_post_format", Type: "string", sanitize: sanitizeAsGiven},
	{Name: "posts_per_page", Option: "posts_per_page", Type: "integer", Default: int64(10), sanitize: func(v any) (string, bool) {
		return strconv.FormatInt(sanitizePostsPerPage(v.(int64)), 10), false
	}},
	{Name: "show_on_front", Option: "show_on_front", Type: "string", sanitize: func(v any) (string, bool) {
		return sanitizeShowOnFront(v.(string)), false
	}},
	{Name: "page_on_front", Option: "page_on_front", Type: "integer", sanitize: sanitizeAbsInt},
	{Name: "page_for_posts", Option: "page_for_posts", Type: "integer", sanitize: sanitizeAbsInt},
	{Name: "default_ping_status", Option: "default_ping_status", Type: "string", Enum: openClosed, sanitize: sanitizeAsGiven},
	{Name: "default_comment_status", Option: "default_comment_status", Type: "string", Enum: openClosed, sanitize: sanitizeAsGiven},
	{Name: "site_logo", Option: "site_logo", Type: "integer", sanitize: func(v any) (string, bool) {
		return strconv.FormatInt(v.(int64), 10), false
	}},
	{Name: "site_icon", Option: "site_icon", Type: "integer", sanitize: sanitizeAbsInt},
}

func sanitizeEscHTML(v any) (string, bool) {
	out, ok := escHTML(v.(string))
	return out, !ok
}

func sanitizeAbsInt(v any) (string, bool) {
	return strconv.FormatInt(absInt(v.(int64)), 10), false
}

func sanitizeAsGiven(v any) (string, bool) { return v.(string), false }

// containsHTTPScheme reports whether s holds "http://" or "https://" in any
// letter case, as sanitize_option('siteurl') requires.
func containsHTTPScheme(s string) bool {
	l := strings.ToLower(s)
	return strings.Contains(l, "http://") || strings.Contains(l, "https://")
}

// settingByName returns the allow-list entry for a REST name.
func settingByName(name string) (settingDef, bool) {
	for _, d := range settingDefs {
		if d.Name == name {
			return d, true
		}
	}
	return settingDef{}, false
}

// validate checks a decoded request value against the setting's schema (type,
// format, enum) and returns it as string, int64 or bool.
func (d settingDef) validate(v any) (any, bool) {
	switch d.Type {
	case "integer":
		n, ok := parseSettingInt(v)
		return n, ok
	case "boolean":
		b, ok := parseSettingBool(v)
		return b, ok
	}
	s, ok := v.(string)
	if !ok {
		return nil, false
	}
	if len(d.Enum) > 0 && !slices.Contains(d.Enum, s) {
		return nil, false
	}
	switch d.Format {
	case "email":
		if !isEmail(s) {
			return nil, false
		}
	case "uri":
		if cleanURL(s) == "" {
			return nil, false
		}
	}
	return s, true
}

// read coerces a stored option string to the setting's type (WordPress's
// prepare_value). A value that does not fit the schema reads as nil.
func (d settingDef) read(stored string) any {
	switch d.Type {
	case "integer":
		if n, ok := parseSettingInt(stored); ok {
			return n
		}
		return nil
	case "boolean":
		switch stored {
		case "", "0", "false":
			return false
		}
		return true
	}
	if len(d.Enum) > 0 && !slices.Contains(d.Enum, stored) {
		return nil
	}
	return stored
}

// InvalidSettingsError lists the keys of a settings write that failed schema
// validation, in handbook order. Nothing was written (Requirement 6.3).
type InvalidSettingsError struct{ Params []string }

func (e *InvalidSettingsError) Error() string {
	return "Invalid parameter(s): " + strings.Join(e.Params, ", ")
}

// ErrInvalidStoredValue is returned when a null write meets a stored value
// that fails its schema (Requirement 6.7).
var ErrInvalidStoredValue = errors.New("content: invalid stored setting value")

// SettingsService reads and writes the 20 allow-listed site settings over the
// options table (M24 Requirements 5-6).
type SettingsService struct {
	opts domain.OptionRepository
	w    domain.OptionWriter
}

// NewSettingsService constructs a SettingsService.
func NewSettingsService(r domain.OptionRepository, w domain.OptionWriter) *SettingsService {
	return &SettingsService{opts: r, w: w}
}

// Get returns every allow-list setting keyed by REST name. It returns
// ErrForbidden without manage_options.
func (s *SettingsService) Get(ctx context.Context, actor auth.Principal) (map[string]any, error) {
	if !auth.CanManageOptions(actor) {
		return nil, ErrForbidden
	}
	return s.read(ctx)
}

// read loads each option one at a time: absent rows take the default, stored
// strings are coerced by type.
func (s *SettingsService) read(ctx context.Context) (map[string]any, error) {
	out := make(map[string]any, len(settingDefs))
	for _, d := range settingDefs {
		v, err := s.opts.Get(ctx, d.Option)
		switch {
		case errors.Is(err, domain.ErrNotFound):
			out[d.Name] = d.Default
		case err != nil:
			return nil, fmt.Errorf("content: read setting %s: %w", d.Name, err)
		default:
			out[d.Name] = d.read(v)
		}
	}
	return out, nil
}

// Update validates every supplied allow-list key, then writes. Keys outside
// the allow-list are ignored. A null value deletes the option. A value the
// sanitize rule rejects leaves the stored value in place without an error.
// It returns the full settings object re-read from storage.
//
// The write loop is not a transaction: OptionWriter has no batch method, and
// WordPress's update_option loop is not atomic either.
func (s *SettingsService) Update(ctx context.Context, actor auth.Principal, patch map[string]json.RawMessage) (map[string]any, error) {
	if !auth.CanManageOptions(actor) {
		return nil, ErrForbidden
	}
	type change struct {
		def   settingDef
		null  bool
		typed any
	}
	var changes []change
	var failed []string
	for _, d := range settingDefs {
		raw, ok := patch[d.Name]
		if !ok {
			continue
		}
		var v any
		dec := json.NewDecoder(strings.NewReader(string(raw)))
		dec.UseNumber()
		if err := dec.Decode(&v); err != nil {
			failed = append(failed, d.Name)
			continue
		}
		if v == nil {
			changes = append(changes, change{def: d, null: true})
			continue
		}
		typed, ok := d.validate(v)
		if !ok {
			failed = append(failed, d.Name)
			continue
		}
		changes = append(changes, change{def: d, typed: typed})
	}
	if len(failed) > 0 {
		return nil, &InvalidSettingsError{Params: failed}
	}

	// A null write over a stored value that does not fit its schema is an
	// error; check every null key before the first write so nothing is written.
	for _, c := range changes {
		if !c.null {
			continue
		}
		v, err := s.opts.Get(ctx, c.def.Option)
		if errors.Is(err, domain.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("content: read setting %s: %w", c.def.Name, err)
		}
		if c.def.read(v) == nil {
			return nil, fmt.Errorf("%w: %s", ErrInvalidStoredValue, c.def.Name)
		}
	}

	for _, c := range changes {
		if c.null {
			if err := s.w.Delete(ctx, c.def.Option); err != nil && !errors.Is(err, domain.ErrNotFound) {
				return nil, fmt.Errorf("content: delete setting %s: %w", c.def.Name, err)
			}
			continue
		}
		out, keep := c.def.sanitize(c.typed)
		if keep {
			continue
		}
		if err := s.w.Set(ctx, c.def.Option, out); err != nil {
			return nil, fmt.Errorf("content: write setting %s: %w", c.def.Name, err)
		}
	}
	return s.read(ctx)
}
