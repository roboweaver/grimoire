package feed

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
)

func TestAtomGolden(t *testing.T) {
	for _, tc := range []struct {
		golden string
		full   bool
	}{{"atom_full.xml", true}, {"atom_summary.xml", false}} {
		t.Run(tc.golden, func(t *testing.T) {
			var buf bytes.Buffer
			c := fixtureChannel()
			c.SelfURL = "https://example.test/feed/atom/"
			if err := WriteAtom(&buf, c, tc.full); err != nil {
				t.Fatal(err)
			}
			assertGolden(t, tc.golden, buf.Bytes())
		})
	}
}

func TestAtomEntryOrder(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteAtom(&buf, fixtureChannel(), true); err != nil {
		t.Fatal(err)
	}
	want := []string{"author", "title", "link", "id", "updated", "published", "category", "category",
		"summary", "content", "link", "link", "thr:total", "link"}
	if got := childNames(t, buf.Bytes(), "entry"); !reflect.DeepEqual(got, want) {
		t.Fatalf("entry order\n got: %v\nwant: %v", got, want)
	}
}

func TestAtomEmptyContentFallsBackToSummary(t *testing.T) {
	c := fixtureChannel()
	c.Items[0].Content = ""
	var buf bytes.Buffer
	if err := WriteAtom(&buf, c, true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), `<![CDATA[<p>Short</p>]]></content>`) {
		t.Fatalf("content does not carry the summary:\n%s", buf.String())
	}
}

func TestAtomAuthorURIOnlyWhenSet(t *testing.T) {
	c := fixtureChannel()
	c.Items[0].AuthorURL = ""
	var buf bytes.Buffer
	if err := WriteAtom(&buf, c, true); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "<uri>") {
		t.Fatalf("uri written for empty AuthorURL:\n%s", buf.String())
	}
}
