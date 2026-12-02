package content

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"reflect"
	"sort"
	"strings"
	"testing"
	"testing/quick"

	"github.com/roboweaver/grimoire/internal/auth"
	"github.com/roboweaver/grimoire/internal/domain"
)

// M24 task 8.1: SettingsService over an in-memory option store that records
// every call.

type memOptions struct {
	rows    map[string]string
	reads   []string
	sets    []string // option names written, in order
	deletes []string
	setErr  error
}

func newMemOptions(rows map[string]string) *memOptions {
	m := map[string]string{}
	for k, v := range rows {
		m[k] = v
	}
	return &memOptions{rows: m}
}

func (m *memOptions) Get(_ context.Context, name string) (string, error) {
	m.reads = append(m.reads, name)
	v, ok := m.rows[name]
	if !ok {
		return "", domain.ErrNotFound
	}
	return v, nil
}

func (m *memOptions) Set(_ context.Context, name, value string) error {
	if m.setErr != nil {
		return m.setErr
	}
	m.sets = append(m.sets, name)
	m.rows[name] = value
	return nil
}

func (m *memOptions) Delete(_ context.Context, name string) error {
	m.deletes = append(m.deletes, name)
	if _, ok := m.rows[name]; !ok {
		return domain.ErrNotFound
	}
	delete(m.rows, name)
	return nil
}

func (m *memOptions) writes() int { return len(m.sets) + len(m.deletes) }

func settingsAdmin() auth.Principal  { return auth.NewPrincipal(1, "admin", []string{"administrator"}) }
func settingsEditor() auth.Principal { return auth.NewPrincipal(2, "ed", []string{"editor"}) }

func patchOf(t *testing.T, body string) map[string]json.RawMessage {
	t.Helper()
	var p map[string]json.RawMessage
	if err := json.Unmarshal([]byte(body), &p); err != nil {
		t.Fatalf("bad patch %q: %v", body, err)
	}
	return p
}

func TestSettingsServiceGetForbidden(t *testing.T) {
	m := newMemOptions(nil)
	svc := NewSettingsService(m, m)
	for _, actor := range []auth.Principal{{}, settingsEditor()} {
		if _, err := svc.Get(context.Background(), actor); !errors.Is(err, ErrForbidden) {
			t.Fatalf("Get err = %v, want ErrForbidden", err)
		}
	}
	if len(m.reads) != 0 {
		t.Fatalf("Get read %v without capability", m.reads)
	}
}

func TestSettingsServiceGetDefaultsAndStoredForms(t *testing.T) {
	m := newMemOptions(map[string]string{
		"blogname":               "A &amp; B",
		"use_smilies":            "",
		"posts_per_page":         "abc",
		"default_comment_status": "open",
		"site_icon":              "42",
	})
	got, err := NewSettingsService(m, m).Get(context.Background(), settingsAdmin())
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if len(got) != 20 {
		t.Fatalf("Get returned %d keys, want 20: %v", len(got), got)
	}
	want := map[string]any{
		"title":                  "A &amp; B",
		"language":               "en_US",
		"use_smilies":            false,
		"posts_per_page":         nil,
		"default_comment_status": "open",
		"site_icon":              int64(42),
		"url":                    nil,
		"default_category":       nil,
	}
	for k, v := range want {
		if !reflect.DeepEqual(got[k], v) {
			t.Errorf("%s = %#v, want %#v", k, got[k], v)
		}
	}
	// With nothing stored the schema defaults appear.
	empty := newMemOptions(nil)
	def, _ := NewSettingsService(empty, empty).Get(context.Background(), settingsAdmin())
	if def["use_smilies"] != true || def["posts_per_page"] != int64(10) || def["language"] != "en_US" || def["title"] != nil {
		t.Errorf("defaults wrong: %v", def)
	}
}

func TestSettingsServiceGetStorageError(t *testing.T) {
	boom := errors.New("boom")
	svc := NewSettingsService(errOptions{boom}, newMemOptions(nil))
	if _, err := svc.Get(context.Background(), settingsAdmin()); !errors.Is(err, boom) {
		t.Fatalf("Get err = %v, want boom", err)
	}
}

type errOptions struct{ err error }

func (e errOptions) Get(context.Context, string) (string, error) { return "", e.err }

func TestSettingsServiceUpdateForbidden(t *testing.T) {
	m := newMemOptions(nil)
	svc := NewSettingsService(m, m)
	_, err := svc.Update(context.Background(), settingsEditor(), patchOf(t, `{"title":"x"}`))
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("err = %v, want ErrForbidden", err)
	}
	if m.writes() != 0 || len(m.reads) != 0 {
		t.Fatalf("touched storage: sets=%v deletes=%v reads=%v", m.sets, m.deletes, m.reads)
	}
}

func TestSettingsServiceUpdateSchemaFailureWritesNothing(t *testing.T) {
	m := newMemOptions(nil)
	svc := NewSettingsService(m, m)
	_, err := svc.Update(context.Background(), settingsAdmin(),
		patchOf(t, `{"title":"ok","posts_per_page":"abc","email":"nope","use_smilies":false}`))
	var inv *InvalidSettingsError
	if !errors.As(err, &inv) {
		t.Fatalf("err = %v, want *InvalidSettingsError", err)
	}
	if want := []string{"email", "posts_per_page"}; !reflect.DeepEqual(inv.Params, want) {
		t.Fatalf("Params = %v, want %v (handbook order)", inv.Params, want)
	}
	if !strings.Contains(inv.Error(), "email") || !strings.Contains(inv.Error(), "posts_per_page") {
		t.Errorf("Error() = %q should name the failing keys", inv.Error())
	}
	if m.writes() != 0 {
		t.Fatalf("wrote despite a schema failure: sets=%v deletes=%v", m.sets, m.deletes)
	}
}

func TestSettingsServiceUpdateWritesStoredForms(t *testing.T) {
	m := newMemOptions(nil)
	svc := NewSettingsService(m, m)
	got, err := svc.Update(context.Background(), settingsAdmin(), patchOf(t,
		`{"title":"A & B","posts_per_page":0,"use_smilies":false,"start_of_week":"2","show_on_front":"zzz","foo":1,"siteurl":"https://evil.test","blogname":"raw"}`))
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	want := map[string]string{
		"blogname": "A &amp; B", "posts_per_page": "1", "use_smilies": "", "start_of_week": "2", "show_on_front": "posts",
	}
	if !reflect.DeepEqual(m.rows, want) {
		t.Fatalf("rows = %v, want %v", m.rows, want)
	}
	if got["title"] != "A &amp; B" || got["posts_per_page"] != int64(1) {
		t.Errorf("returned object = %v", got)
	}
	// Equals a following Get.
	next, _ := svc.Get(context.Background(), settingsAdmin())
	if !reflect.DeepEqual(got, next) {
		t.Errorf("Update result differs from Get:\n%v\n%v", got, next)
	}
}

func TestSettingsServiceUpdateNullDeletes(t *testing.T) {
	m := newMemOptions(map[string]string{"blogname": "x"})
	svc := NewSettingsService(m, m)
	got, err := svc.Update(context.Background(), settingsAdmin(), patchOf(t, `{"title":null,"page_on_front":null}`))
	if err != nil {
		t.Fatalf("Update: %v (ErrNotFound from Delete must be success)", err)
	}
	if got["title"] != nil {
		t.Errorf("title = %v, want nil", got["title"])
	}
	if want := []string{"blogname", "page_on_front"}; !reflect.DeepEqual(m.deletes, want) {
		t.Errorf("deletes = %v, want %v", m.deletes, want)
	}
}

func TestSettingsServiceUpdateNullOverInvalidStored(t *testing.T) {
	m := newMemOptions(map[string]string{"posts_per_page": "abc", "blogname": "x"})
	svc := NewSettingsService(m, m)
	_, err := svc.Update(context.Background(), settingsAdmin(), patchOf(t, `{"title":null,"posts_per_page":null}`))
	if !errors.Is(err, ErrInvalidStoredValue) {
		t.Fatalf("err = %v, want ErrInvalidStoredValue", err)
	}
	if m.writes() != 0 {
		t.Fatalf("wrote despite the error: sets=%v deletes=%v", m.sets, m.deletes)
	}
}

func TestSettingsServiceUpdateSanitizeRejectionKeepsStored(t *testing.T) {
	m := newMemOptions(map[string]string{"timezone_string": "UTC", "siteurl": "https://old.test", "WPLANG": ""})
	svc := NewSettingsService(m, m)
	got, err := svc.Update(context.Background(), settingsAdmin(), patchOf(t,
		`{"timezone":"Mars/Base","url":"ftp://new.test","language":"fr_FR","title":"T"}`))
	if err != nil {
		t.Fatalf("Update: %v (sanitize rejection is not an error)", err)
	}
	if m.rows["timezone_string"] != "UTC" || m.rows["siteurl"] != "https://old.test" || m.rows["WPLANG"] != "" {
		t.Errorf("rejected values were written: %v", m.rows)
	}
	if !reflect.DeepEqual(m.sets, []string{"blogname"}) {
		t.Errorf("sets = %v, want only blogname", m.sets)
	}
	if got["timezone"] != "UTC" || got["url"] != "https://old.test" {
		t.Errorf("returned object should show kept values: %v", got)
	}
}

func TestSettingsServiceUpdateURLWritesSiteurlOnly(t *testing.T) {
	m := newMemOptions(map[string]string{"home": "https://home.test"})
	svc := NewSettingsService(m, m)
	if _, err := svc.Update(context.Background(), settingsAdmin(), patchOf(t, `{"url":"https://x.test"}`)); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if !reflect.DeepEqual(m.sets, []string{"siteurl"}) || m.rows["home"] != "https://home.test" {
		t.Fatalf("sets = %v rows = %v, want siteurl only", m.sets, m.rows)
	}
}

func TestSettingsServiceUpdateStorageError(t *testing.T) {
	m := newMemOptions(nil)
	m.setErr = errors.New("disk full")
	svc := NewSettingsService(m, m)
	_, err := svc.Update(context.Background(), settingsAdmin(), patchOf(t, `{"title":"x"}`))
	if err == nil || errors.Is(err, ErrForbidden) || errors.Is(err, ErrInvalidStoredValue) {
		t.Fatalf("err = %v, want the storage error", err)
	}
	var inv *InvalidSettingsError
	if errors.As(err, &inv) {
		t.Fatalf("storage error must not be an InvalidSettingsError")
	}
}

// settingsPatchCase is a generated patch over valid and invalid values.
type settingsPatchCase struct{ Body string }

func (settingsPatchCase) Generate(r *rand.Rand, _ int) reflect.Value {
	vals := map[string][]string{
		"title":                  {`"T & x"`, `1`, `null`, `"it's"`},
		"email":                  {`"a@b.co"`, `"nope"`, `null`},
		"url":                    {`"https://x.test"`, `"javascript:x"`, `"ftp://x.test"`},
		"posts_per_page":         {`5`, `0`, `-9`, `"abc"`, `null`},
		"use_smilies":            {`true`, `"0"`, `"maybe"`},
		"default_comment_status": {`"open"`, `"closed"`, `"nope"`},
		"timezone":               {`"Europe/Paris"`, `"Mars/Base"`, `""`},
		"show_on_front":          {`"page"`, `"x"`},
		"unknown_key":            {`1`},
		"siteurl":                {`"https://evil.test"`},
	}
	var names []string
	for k := range vals {
		names = append(names, k)
	}
	sort.Strings(names)
	var parts []string
	for _, k := range names {
		if r.Intn(2) == 0 {
			continue
		}
		v := vals[k][r.Intn(len(vals[k]))]
		parts = append(parts, fmt.Sprintf("%q:%s", k, v))
	}
	return reflect.ValueOf(settingsPatchCase{Body: "{" + strings.Join(parts, ",") + "}"})
}

func settingsQuickConfig() *quick.Config {
	return &quick.Config{MaxCount: 500, Rand: rand.New(rand.NewSource(24))}
}

// P1: a patch with a schema failure writes nothing.
// P2: written option names are a subset of the 20 option names.
// P3: after Update, Get returns for each valid supplied key the sanitized
// value or the unchanged stored value.
func TestPropertySettingsService(t *testing.T) {
	allowed := map[string]bool{}
	for _, d := range settingDefs {
		allowed[d.Option] = true
	}
	stored := map[string]string{"blogname": "old", "admin_email": "old@x.co", "siteurl": "https://old.test", "timezone_string": "UTC"}
	f := func(c settingsPatchCase) bool {
		m := newMemOptions(stored)
		svc := NewSettingsService(m, m)
		patch := patchOf(t, c.Body)
		before, _ := svc.Get(context.Background(), settingsAdmin())
		got, err := svc.Update(context.Background(), settingsAdmin(), patch)

		failing := false
		for _, d := range settingDefs {
			raw, ok := patch[d.Name]
			if !ok || string(raw) == "null" {
				continue
			}
			var v any
			dec := json.NewDecoder(strings.NewReader(string(raw)))
			dec.UseNumber()
			_ = dec.Decode(&v)
			if _, ok := d.validate(v); !ok {
				failing = true
			}
		}
		var inv *InvalidSettingsError
		if failing { // P1
			return errors.As(err, &inv) && m.writes() == 0
		}
		if err != nil {
			return false
		}
		for _, n := range append(append([]string{}, m.sets...), m.deletes...) { // P2
			if !allowed[n] {
				return false
			}
		}
		for _, d := range settingDefs { // P3
			raw, ok := patch[d.Name]
			if !ok || string(raw) == "null" {
				continue
			}
			var v any
			dec := json.NewDecoder(strings.NewReader(string(raw)))
			dec.UseNumber()
			_ = dec.Decode(&v)
			typed, _ := d.validate(v)
			out, keep := d.sanitize(typed)
			if keep {
				if !reflect.DeepEqual(got[d.Name], before[d.Name]) {
					return false
				}
			} else if !reflect.DeepEqual(got[d.Name], d.read(out)) {
				return false
			}
		}
		return true
	}
	if err := quick.Check(f, settingsQuickConfig()); err != nil {
		t.Error(err)
	}
}
