package content

import (
	"context"
	"errors"
	"testing"
)

func feedSettingsFor(values map[string]string) FeedSettings {
	return NewOptionService(&fakeOptionRepo{values: values}).Feed(context.Background())
}

func TestFeedSettingsDefaults(t *testing.T) {
	got := feedSettingsFor(nil)
	if got.PerFeed != 10 || got.UseExcerpt || got.Language != "en-US" {
		t.Fatalf("defaults = %+v, want {10 false en-US}", got)
	}
}

func TestFeedSettingsBounds(t *testing.T) {
	for raw, want := range map[string]int{"0": 10, "-3": 10, "abc": 10, " 7 ": 7, "500": 100, "100": 100, "1": 1} {
		if got := feedSettingsFor(map[string]string{OptionPostsPerRSS: raw}).PerFeed; got != want {
			t.Errorf("posts_per_rss %q = %d, want %d", raw, got, want)
		}
	}
}

func TestFeedSettingsUseExcerpt(t *testing.T) {
	for raw, want := range map[string]bool{"1": true, "0": false, "": false, "yes": false} {
		if got := feedSettingsFor(map[string]string{OptionRSSUseExcerpt: raw}).UseExcerpt; got != want {
			t.Errorf("rss_use_excerpt %q = %v, want %v", raw, got, want)
		}
	}
}

func TestFeedSettingsLanguage(t *testing.T) {
	if got := feedSettingsFor(map[string]string{OptionWPLang: "de_DE"}).Language; got != "de-DE" {
		t.Fatalf("Language = %q, want de-DE", got)
	}
	if got := feedSettingsFor(map[string]string{OptionWPLang: ""}).Language; got != "en-US" {
		t.Fatalf("empty WPLANG = %q, want en-US", got)
	}
}

func TestPublic(t *testing.T) {
	ctx := context.Background()
	for raw, want := range map[string]bool{"1": true, "": false, "0": false, "2": true} {
		got, err := NewOptionService(&fakeOptionRepo{values: map[string]string{OptionBlogPublic: raw}}).Public(ctx)
		if err != nil || got != want {
			t.Errorf("blog_public %q = %v, %v; want %v, nil", raw, got, err, want)
		}
	}
	boom := errors.New("db down")
	got, err := NewOptionService(&fakeOptionRepo{err: boom}).Public(ctx)
	if !errors.Is(err, boom) || got {
		t.Fatalf("error case = %v, %v; want false, %v", got, err, boom)
	}
	got, err = NewOptionService(&fakeOptionRepo{values: map[string]string{}}).Public(ctx)
	if err != nil || got {
		t.Fatalf("absent = %v, %v; want false, nil", got, err)
	}
}
