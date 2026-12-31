package feed

import (
	"bytes"
	"encoding/xml"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

// The goldens in testdata/golden are derived by hand from design.md and the
// element order of core's feed-rss2.php / feed-atom.php. The plugin-free
// captures in testdata/wp carry core-only elements (generator, image, CDATA
// titles) that grimoire deliberately does not write, so they are used for the
// element-order cross-check only (TestOrderMatchesCapture).

func utc(y int, m time.Month, d, h, mi, s int) time.Time {
	return time.Date(y, m, d, h, mi, s, 0, time.UTC)
}

func fixtureChannel() Channel {
	return Channel{
		Title:       "Example Site",
		Link:        "https://example.test",
		Description: "Just another example site",
		Language:    "en-US",
		SelfURL:     "https://example.test/feed/",
		Updated:     utc(2026, 11, 29, 17, 2, 15),
		Items: []Item{{
			Title:          "Hello & <World>",
			Link:           "https://example.test/hello/",
			GUID:           "https://example.test/?p=1",
			Creator:        "Example Author",
			AuthorURL:      "https://author.example.test/",
			Published:      utc(2026, 9, 20, 19, 53, 34),
			Updated:        utc(2026, 10, 25, 2, 58, 22),
			Categories:     []string{"Mac", "Technology"},
			Summary:        "<p>Short</p>",
			Content:        "<p>Full &amp; long</p>",
			CommentsURL:    "https://example.test/hello/#comments",
			CommentFeedURL: "https://example.test/hello/feed/",
			CommentCount:   2,
			HasReplies:     true,
			Enclosures:     []Enclosure{{URL: "https://example.test/a.mp3", Length: 12345, Type: "audio/mpeg"}},
		}},
	}
}

// canon decodes XML into a token list with whitespace-only text dropped,
// adjacent text merged, and CDATA indistinguishable from escaped text.
func canon(t *testing.T, doc []byte) []string {
	t.Helper()
	dec := xml.NewDecoder(bytes.NewReader(doc))
	var out []string
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatalf("not well-formed: %v\n%s", err, doc)
		}
		switch v := tok.(type) {
		case xml.StartElement:
			s := "<" + v.Name.Space + "|" + v.Name.Local
			for _, a := range v.Attr {
				s += " " + a.Name.Space + "|" + a.Name.Local + "=" + a.Value
			}
			out = append(out, s)
		case xml.EndElement:
			out = append(out, "</"+v.Name.Space+"|"+v.Name.Local)
		case xml.CharData:
			txt := string(v)
			if strings.TrimSpace(txt) == "" {
				continue
			}
			if n := len(out); n > 0 && strings.HasPrefix(out[n-1], "#") {
				out[n-1] += txt
			} else {
				out = append(out, "#"+txt)
			}
		case xml.ProcInst:
			out = append(out, "?"+v.Target+" "+string(v.Inst))
		}
	}
}

func assertGolden(t *testing.T, name string, got []byte) {
	t.Helper()
	want, err := os.ReadFile("testdata/golden/" + name)
	if err != nil {
		t.Fatal(err)
	}
	if g, w := canon(t, got), canon(t, want); !reflect.DeepEqual(g, w) {
		t.Fatalf("%s mismatch\n got: %q\nwant: %q\nraw:\n%s", name, g, w, got)
	}
}

func TestRSS2Golden(t *testing.T) {
	for _, tc := range []struct {
		golden string
		full   bool
	}{{"rss2_full.xml", true}, {"rss2_summary.xml", false}} {
		t.Run(tc.golden, func(t *testing.T) {
			var buf bytes.Buffer
			if err := WriteRSS2(&buf, fixtureChannel(), tc.full); err != nil {
				t.Fatal(err)
			}
			assertGolden(t, tc.golden, buf.Bytes())
		})
	}
}

// names returns "prefix:local" for every start element at the given depth
// below the first element named parent.
func childNames(t *testing.T, doc []byte, parent string) []string {
	t.Helper()
	prefixes := map[string]string{
		"http://purl.org/rss/1.0/modules/content/":     "content",
		"http://wellformedweb.org/CommentAPI/":         "wfw",
		"http://purl.org/dc/elements/1.1/":             "dc",
		"http://www.w3.org/2005/Atom":                  "",
		"http://purl.org/rss/1.0/modules/syndication/": "sy",
		"http://purl.org/rss/1.0/modules/slash/":       "slash",
		"http://purl.org/syndication/thread/1.0":       "thr",
	}
	dec := xml.NewDecoder(bytes.NewReader(doc))
	var out []string
	depth, in := 0, false
	for {
		tok, err := dec.Token()
		if err != nil {
			return out
		}
		switch v := tok.(type) {
		case xml.StartElement:
			if in && depth == 1 {
				n := v.Name.Local
				if p := prefixes[v.Name.Space]; p != "" {
					n = p + ":" + n
				}
				out = append(out, n)
			}
			if !in && v.Name.Local == parent {
				in, depth = true, 0
			}
			if in {
				depth++
			}
		case xml.EndElement:
			if in {
				depth--
				if depth == 0 {
					return out
				}
			}
		}
	}
}

func TestRSS2ElementOrder(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteRSS2(&buf, fixtureChannel(), true); err != nil {
		t.Fatal(err)
	}
	want := []string{"title", "link", "comments", "dc:creator", "pubDate", "category", "category", "guid",
		"description", "content:encoded", "wfw:commentRss", "slash:comments", "enclosure"}
	if got := childNames(t, buf.Bytes(), "item"); !reflect.DeepEqual(got, want) {
		t.Fatalf("item order\n got: %v\nwant: %v", got, want)
	}
}

func TestRSS2Namespaces(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteRSS2(&buf, fixtureChannel(), true); err != nil {
		t.Fatal(err)
	}
	dec := xml.NewDecoder(&buf)
	for {
		tok, err := dec.Token()
		if err != nil {
			t.Fatal("no rss element")
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		got := map[string]string{}
		for _, a := range se.Attr {
			if a.Name.Space == "xmlns" {
				got[a.Name.Local] = a.Value
			}
			if a.Name.Local == "version" {
				got["version"] = a.Value
			}
		}
		want := map[string]string{
			"version": "2.0",
			"content": "http://purl.org/rss/1.0/modules/content/",
			"wfw":     "http://wellformedweb.org/CommentAPI/",
			"dc":      "http://purl.org/dc/elements/1.1/",
			"atom":    "http://www.w3.org/2005/Atom",
			"sy":      "http://purl.org/rss/1.0/modules/syndication/",
			"slash":   "http://purl.org/rss/1.0/modules/slash/",
		}
		if se.Name.Local != "rss" || !reflect.DeepEqual(got, want) {
			t.Fatalf("root %s attrs %v", se.Name.Local, got)
		}
		return
	}
}

func TestEmptyContentFallsBackToSummary(t *testing.T) {
	c := fixtureChannel()
	c.Items[0].Content = ""
	var buf bytes.Buffer
	if err := WriteRSS2(&buf, c, true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "<content:encoded><![CDATA[<p>Short</p>]]></content:encoded>") {
		t.Fatalf("content:encoded does not carry the summary:\n%s", buf.String())
	}
}

func TestCDATASplit(t *testing.T) {
	c := fixtureChannel()
	c.Items[0].Content = "a ]]> b"
	c.Items[0].Summary = "s ]]> t"
	for name, write := range map[string]func(*bytes.Buffer) error{
		"rss":  func(b *bytes.Buffer) error { return WriteRSS2(b, c, true) },
		"atom": func(b *bytes.Buffer) error { return WriteAtom(b, c, true) },
	} {
		var buf bytes.Buffer
		if err := write(&buf); err != nil {
			t.Fatal(err)
		}
		s := buf.String()
		if !strings.Contains(s, "<![CDATA[a ]]&gt; b]]>") || !strings.Contains(s, "<![CDATA[s ]]&gt; t]]>") {
			t.Errorf("%s: ]]> not written as ]]&gt;:\n%s", name, s)
		}
		if strings.Contains(s, "a ]]> b") || strings.Contains(s, "]]]]>") {
			t.Errorf("%s: CDATA section can be closed early:\n%s", name, s)
		}
		canon(t, buf.Bytes())
	}
}

func TestDatesUTC(t *testing.T) {
	zone := time.FixedZone("x", 2*3600)
	c := fixtureChannel()
	c.Updated = time.Date(2026, 11, 29, 19, 2, 15, 0, zone)
	c.Items[0].Published = time.Date(2026, 9, 20, 21, 53, 34, 0, zone)
	c.Items[0].Updated = time.Date(2026, 10, 25, 4, 58, 22, 0, zone)
	var r, a bytes.Buffer
	if err := WriteRSS2(&r, c, true); err != nil {
		t.Fatal(err)
	}
	if err := WriteAtom(&a, c, true); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<lastBuildDate>Sun, 29 Nov 2026 17:02:15 +0000</lastBuildDate>", "<pubDate>Sun, 20 Sep 2026 19:53:34 +0000</pubDate>"} {
		if !strings.Contains(r.String(), want) {
			t.Errorf("rss missing %s", want)
		}
	}
	for _, want := range []string{"<updated>2026-11-29T17:02:15Z</updated>", "<published>2026-09-20T19:53:34Z</published>", "<updated>2026-10-25T02:58:22Z</updated>"} {
		if !strings.Contains(a.String(), want) {
			t.Errorf("atom missing %s", want)
		}
	}
}

func TestNoGeneratorElement(t *testing.T) {
	var r, a, cr, ca bytes.Buffer
	_ = WriteRSS2(&r, fixtureChannel(), true)
	_ = WriteAtom(&a, fixtureChannel(), true)
	_ = WriteCommentsRSS2(&cr, fixtureCommentChannel())
	_ = WriteCommentsAtom(&ca, fixtureCommentChannel())
	for _, b := range []*bytes.Buffer{&r, &a, &cr, &ca} {
		if b.Len() == 0 || strings.Contains(strings.ToLower(b.String()), "generator") {
			t.Errorf("empty output or generator element:\n%s", b.String())
		}
	}
}

func TestRSS2OptionalElementsOmitted(t *testing.T) {
	c := fixtureChannel()
	it := &c.Items[0]
	it.HasReplies, it.CommentFeedURL, it.CommentsURL, it.Enclosures, it.Categories = false, "", "", nil, nil
	var buf bytes.Buffer
	if err := WriteRSS2(&buf, c, true); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"<comments", "wfw:commentRss", "slash:comments", "<enclosure", "<category"} {
		if strings.Contains(buf.String(), n) {
			t.Errorf("unexpected %s", n)
		}
	}
}

// TestOrderMatchesCapture checks that the element order of a real WordPress
// item (testdata/wp) is a subsequence of the order the writers produce.
func TestOrderMatchesCapture(t *testing.T) {
	for _, tc := range []struct {
		file, parent string
		write        func(*bytes.Buffer) error
	}{
		{"testdata/wp/feed_rss2.xml", "item", func(b *bytes.Buffer) error { return WriteRSS2(b, fixtureChannel(), true) }},
		{"testdata/wp/feed_atom.xml", "entry", func(b *bytes.Buffer) error { return WriteAtom(b, fixtureChannel(), true) }},
	} {
		raw, err := os.ReadFile(tc.file)
		if err != nil {
			t.Skipf("capture absent: %v", err)
		}
		var buf bytes.Buffer
		if err := tc.write(&buf); err != nil {
			t.Fatal(err)
		}
		ours := dedupe(childNames(t, buf.Bytes(), tc.parent))
		i := 0
		for _, n := range dedupe(childNames(t, raw, tc.parent)) {
			if n == "post-id" { // core 7.x element grimoire does not write
				continue
			}
			for i < len(ours) && ours[i] != n {
				i++
			}
			if i == len(ours) {
				t.Fatalf("%s: capture element %q out of order against %v", tc.file, n, ours)
			}
			i++
		}
	}
}

// dedupe collapses runs of the same name (a capture has three categories,
// the fixture two).
func dedupe(in []string) []string {
	var out []string
	for _, n := range in {
		if len(out) == 0 || out[len(out)-1] != n {
			out = append(out, n)
		}
	}
	return out
}
