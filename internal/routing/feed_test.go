package routing

import (
	"math/rand"
	"strings"
	"testing"
	"testing/quick"
)

func TestSplitFeedSuffix(t *testing.T) {
	cases := []struct {
		in, base, typ string
		ok            bool
	}{
		{"/feed/", "", "rss2", true},
		{"/feed", "", "rss2", true},
		{"/feed/feed/", "", "rss2", true},
		{"/feed/atom/", "", "atom", true},
		{"/feed/rss2", "", "rss2", true},
		{"/category/a/b/feed/", "/category/a/b", "rss2", true},
		{"/2024/05/hello/feed/atom/", "/2024/05/hello", "atom", true},
		{"/tag/x/feed/feed/", "/tag/x", "rss2", true},
		{"/feed/rss/", "", "", false},
		{"/feed/rdf/", "", "", false},
		{"/atom/", "", "", false},
		{"/feedx/", "", "", false},
		{"/a/feed/b/", "", "", false},
		{"/feed/atom/extra/", "", "", false},
		{"//feed//", "", "", false},
		{"/a//feed/", "", "", false},
		{"/Feed/", "", "", false},
		{"/", "", "", false},
		{"", "", "", false},
	}
	for _, c := range cases {
		base, typ, ok := SplitFeedSuffix(c.in)
		if base != c.base || typ != c.typ || ok != c.ok {
			t.Errorf("SplitFeedSuffix(%q) = %q, %q, %v; want %q, %q, %v", c.in, base, typ, ok, c.base, c.typ, c.ok)
		}
	}
}

func TestSplitFeedSuffixHostile(t *testing.T) {
	path := strings.Repeat("/a", 100000) + "/feed/atom/"
	allocs := testing.AllocsPerRun(10, func() {
		if _, _, ok := SplitFeedSuffix(path); !ok {
			t.Fatal("hostile path did not match")
		}
	})
	if allocs != 0 {
		t.Fatalf("allocations = %v, want 0 (constant in path length)", allocs)
	}
	noMatch := strings.Repeat("/a", 100000)
	if allocs := testing.AllocsPerRun(10, func() { _, _, _ = SplitFeedSuffix(noMatch) }); allocs != 0 {
		t.Fatalf("no-match allocations = %v, want 0", allocs)
	}
}

func TestFeedPathRoundTrip(t *testing.T) {
	if got := FeedPath("", "rss2"); got != "/feed/" {
		t.Fatalf("FeedPath site rss2 = %q", got)
	}
	if got := FeedPath("/category/a", "atom"); got != "/category/a/feed/atom/" {
		t.Fatalf("FeedPath atom = %q", got)
	}
	f := func(segs []uint8, atom bool) bool {
		var b strings.Builder
		if len(segs) > 8 {
			segs = segs[:8]
		}
		for _, s := range segs {
			b.WriteString("/s" + string(rune('a'+s%26)))
		}
		typ := "rss2"
		if atom {
			typ = "atom"
		}
		base, gotTyp, ok := SplitFeedSuffix(FeedPath(b.String(), typ))
		return ok && base == b.String() && gotTyp == typ
	}
	if err := quick.Check(f, &quick.Config{MaxCount: 500, Rand: rand.New(rand.NewSource(28))}); err != nil {
		t.Fatal(err)
	}
}
