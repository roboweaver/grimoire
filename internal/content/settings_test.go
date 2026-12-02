package content

import (
	"encoding/json"
	"reflect"
	"testing"
)

// M24 task 7.1: the settings allow-list and the per-setting rules.

func TestSettingsAllowList(t *testing.T) {
	want := []string{
		"title", "description", "url", "email", "timezone", "date_format", "time_format",
		"start_of_week", "language", "use_smilies", "default_category", "default_post_format",
		"posts_per_page", "show_on_front", "page_on_front", "page_for_posts",
		"default_ping_status", "default_comment_status", "site_logo", "site_icon",
	}
	var got []string
	for _, d := range settingDefs {
		got = append(got, d.Name)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("allow-list = %v\nwant %v", got, want)
	}
}

func TestSettingsOptionNames(t *testing.T) {
	want := map[string]string{
		"title": "blogname", "description": "blogdescription", "url": "siteurl", "email": "admin_email",
		"timezone": "timezone_string", "language": "WPLANG", "start_of_week": "start_of_week",
		"use_smilies": "use_smilies", "posts_per_page": "posts_per_page",
	}
	for name, opt := range want {
		d, ok := settingByName(name)
		if !ok || d.Option != opt {
			t.Errorf("%s option = %q (found %v), want %q", name, d.Option, ok, opt)
		}
	}
}

func TestSettingsDefaults(t *testing.T) {
	for _, d := range settingDefs {
		var want any
		switch d.Name {
		case "language":
			want = "en_US"
		case "use_smilies":
			want = true
		case "posts_per_page":
			want = int64(10)
		}
		if !reflect.DeepEqual(d.Default, want) {
			t.Errorf("%s default = %#v, want %#v", d.Name, d.Default, want)
		}
	}
}

// settingRow is one row of the design "Settings table": a REST value in, and
// either the stored string out or a keep (the stored value is left alone).
type settingRow struct {
	name string
	in   any // as json.Unmarshal with UseNumber would produce
	out  string
	keep bool
}

func TestSettingsTable(t *testing.T) {
	n := func(s string) json.Number { return json.Number(s) }
	rows := []settingRow{
		{"title", "A & B", "A &amp; B", false},
		{"title", "It's \"x\" <b>", "It&#039;s &quot;x&quot; &lt;b&gt;", false},
		{"title", "A &amp; B", "A &amp; B", false},
		{"title", "bad \xff", "", true},
		{"description", "Tom & Jerry", "Tom &amp; Jerry", false},
		{"url", "https://x.test/a b", "https://x.test/ab", false},
		{"url", "HTTP://X.test", "HTTP://X.test", false},
		{"url", "ftp://x.test", "", true},
		{"email", "a@b.co", "a@b.co", false},
		{"timezone", "Europe/Paris", "Europe/Paris", false},
		{"timezone", "", "", false},
		{"timezone", "Mars/Base", "", true},
		{"timezone", "local", "", true},
		{"date_format", "<b>F j</b>, Y", "F j, Y", false},
		{"time_format", "g:i a", "g:i a", false},
		{"start_of_week", n("1"), "1", false},
		{"start_of_week", "3", "3", false},
		{"start_of_week", n("-2"), "2", false},
		{"language", "", "", false},
		{"language", "fr_FR", "", true},
		{"use_smilies", true, "1", false},
		{"use_smilies", false, "", false},
		{"use_smilies", "false", "", false},
		{"use_smilies", n("1"), "1", false},
		{"default_category", n("4"), "4", false},
		{"default_category", n("-4"), "4", false},
		{"default_post_format", "aside", "aside", false},
		{"posts_per_page", n("7"), "7", false},
		{"posts_per_page", n("0"), "1", false},
		{"posts_per_page", n("-5"), "5", false},
		{"posts_per_page", n("-1"), "-1", false},
		{"show_on_front", "page", "page", false},
		{"show_on_front", "bogus", "posts", false},
		{"page_on_front", n("12"), "12", false},
		{"page_for_posts", n("-12"), "12", false},
		{"default_ping_status", "open", "open", false},
		{"default_ping_status", "closed", "closed", false},
		{"default_comment_status", "open", "open", false},
		{"site_logo", n("9"), "9", false},
		{"site_logo", n("-9"), "-9", false},
		{"site_icon", n("-9"), "9", false},
	}
	for _, r := range rows {
		d, ok := settingByName(r.name)
		if !ok {
			t.Fatalf("no setting %q", r.name)
		}
		typed, ok := d.validate(r.in)
		if !ok {
			t.Errorf("%s: validate(%#v) failed, want pass", r.name, r.in)
			continue
		}
		out, keep := d.sanitize(typed)
		if keep != r.keep || (!keep && out != r.out) {
			t.Errorf("%s: sanitize(%#v) = (%q, keep=%v), want (%q, keep=%v)", r.name, r.in, out, keep, r.out, r.keep)
		}
	}
}

func TestSettingsSchemaFailures(t *testing.T) {
	n := func(s string) json.Number { return json.Number(s) }
	rows := []struct {
		name string
		in   any
	}{
		{"title", n("1")},
		{"title", true},
		{"url", "javascript:alert(1)"},
		{"url", ""},
		{"url", "no-scheme.test"},
		{"email", "nope"},
		{"email", ""},
		{"start_of_week", "x"},
		{"start_of_week", n("5.5")},
		{"posts_per_page", "abc"},
		{"use_smilies", "yes"},
		{"default_ping_status", "maybe"},
		{"default_comment_status", ""},
		{"default_comment_status", n("0")},
		{"site_logo", "1.5"},
	}
	for _, r := range rows {
		d, _ := settingByName(r.name)
		if _, ok := d.validate(r.in); ok {
			t.Errorf("%s: validate(%#v) passed, want failure", r.name, r.in)
		}
	}
}
