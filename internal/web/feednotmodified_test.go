package web

import (
	"testing"
	"time"
)

// M28 PR 1: feedNotModified is core's 304 rule (WP::send_headers). It is
// tested as a truth table over the four header combinations, plus the ETag
// list forms.
func TestFeedNotModified(t *testing.T) {
	last := time.Date(2024, 6, 6, 12, 0, 0, 0, time.UTC)
	const etag = `"abc"`
	at := func(d time.Duration) string { return last.Add(d).UTC().Format("Mon, 02 Jan 2006 15:04:05 GMT") }
	cases := []struct {
		name     string
		inm, ims string
		want     bool
	}{
		{"neither header", "", "", false},
		{"etag only, match", etag, "", true},
		{"etag only, differs", `"zzz"`, "", false},
		{"etag only, star", "*", "", true},
		{"etag only, weak", `W/"abc"`, "", true},
		{"etag only, list", `"x", "abc" , "y"`, "", true},
		{"etag only, list without match", `"x","y"`, "", false},
		{"date only, equal", "", at(0), true},
		{"date only, later", "", at(time.Hour), true},
		{"date only, earlier", "", at(-time.Second), false},
		{"date only, unparsable", "", "yesterday", false},
		{"both, both match", etag, at(0), true},
		{"both, etag only matches", etag, at(-time.Hour), false},
		{"both, date only matches", `"zzz"`, at(time.Hour), false},
		{"both, neither matches", `"zzz"`, at(-time.Hour), false},
		{"both, unparsable date, etag matches", etag, "yesterday", true},
	}
	for _, c := range cases {
		if got := feedNotModified(c.inm, c.ims, etag, last); got != c.want {
			t.Errorf("%s: feedNotModified(%q, %q) = %v, want %v", c.name, c.inm, c.ims, got, c.want)
		}
	}
}

func TestFeedNotModifiedIgnoresSubSecond(t *testing.T) {
	last := time.Date(2024, 6, 6, 12, 0, 0, 900_000_000, time.UTC)
	if !feedNotModified("", "Thu, 06 Jun 2024 12:00:00 GMT", `"a"`, last) {
		t.Error("Last-Modified has second resolution; a client echoing it must get 304")
	}
}
