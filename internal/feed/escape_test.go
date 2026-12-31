package feed

import (
	"bytes"
	"encoding/xml"
	"io"
	"strings"
	"testing"
	"testing/quick"
)

func TestCleanXML(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"nul", "a\x00b", "ab"},
		{"u0001", "a\x01b", "ab"},
		{"fffe", "a\ufffeb", "ab"},
		{"ffff", "a\uffffb", "ab"},
		{"unpaired surrogate bytes", "a\xed\xa0\x80b", "ab"},
		{"invalid utf8", "a\xffb", "ab"},
		{"tab newline cr", "a\t\n\rb", "a\t\n\rb"},
		{"astral", "a\U0001F600b", "a\U0001F600b"},
		{"real U+FFFD", "a\ufffdb", "a\ufffdb"},
		{"empty", "", ""},
	} {
		if got := cleanXML(tc.in); got != tc.want {
			t.Errorf("%s: cleanXML(%q) = %q, want %q", tc.name, tc.in, got, tc.want)
		}
	}
}

func decodesInElement(s string) bool {
	dec := xml.NewDecoder(strings.NewReader("<a>" + s + "</a>"))
	for {
		if _, err := dec.Token(); err == io.EOF {
			return true
		} else if err != nil {
			return false
		}
	}
}

func TestCleanXMLProperty(t *testing.T) {
	// "<" and "&" are markup, so they are stripped from the generated input
	// before the check; cleanXML's job is the Char production, not escaping.
	strip := strings.NewReplacer("<", "", "&", "")
	if err := quick.Check(func(s string) bool { return decodesInElement(cleanXML(strip.Replace(s))) }, nil); err != nil {
		t.Fatal(err)
	}
	if err := quick.Check(func(b []byte) bool { return decodesInElement(cleanXML(strip.Replace(string(b)))) }, nil); err != nil {
		t.Fatal(err)
	}
}

func TestCleanXMLReachesOutput(t *testing.T) {
	c := fixtureChannel()
	c.Title = "T\x00\x01\ufffe"
	c.Items[0].Title = "Q\xed\xa0\x80"
	c.Items[0].Content = "c\x00\x01<p>x</p>"
	c.Items[0].Categories = []string{"k\x00"}
	var r, a bytes.Buffer
	if err := WriteRSS2(&r, c, true); err != nil {
		t.Fatal(err)
	}
	if err := WriteAtom(&a, c, true); err != nil {
		t.Fatal(err)
	}
	canon(t, r.Bytes())
	canon(t, a.Bytes())
}

func TestEscapeAttributes(t *testing.T) {
	const url = `https://example.test/a.mp3?x="1"&y=<2>`
	const cat = `a"b<c&d`
	c := fixtureChannel()
	c.Items[0].Enclosures = []Enclosure{{URL: url, Length: 1, Type: `audio/"x"<`}}
	c.Items[0].Categories = []string{cat}
	for name, write := range map[string]func(*bytes.Buffer) error{
		"rss":  func(b *bytes.Buffer) error { return WriteRSS2(b, c, true) },
		"atom": func(b *bytes.Buffer) error { return WriteAtom(b, c, true) },
	} {
		var buf bytes.Buffer
		if err := write(&buf); err != nil {
			t.Fatal(err)
		}
		dec := xml.NewDecoder(&buf)
		var seenURL, seenType, seenCat bool
		for {
			tok, err := dec.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if se, ok := tok.(xml.StartElement); ok {
				for _, a := range se.Attr {
					switch {
					case a.Value == url:
						seenURL = true
					case a.Value == `audio/"x"<`:
						seenType = true
					case a.Value == cat:
						seenCat = true
					}
				}
			}
			if cd, ok := tok.(xml.CharData); ok && string(cd) == cat {
				seenCat = true
			}
		}
		if !seenURL || !seenType || !seenCat {
			t.Errorf("%s: values did not round-trip (url=%v type=%v cat=%v)", name, seenURL, seenType, seenCat)
		}
	}
}

func TestPlainText(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"<p>Nice &amp; good</p>", "Nice & good"},
		{"a <b>bold</b> <a href=\"x>y\">link</a>", "a bold link"},
		{"1 < 2", "1 < 2"},
		{"x\x00y", "xy"},
		{"  <p> hi </p>\n", "hi"},
		{"", ""},
	} {
		if got := PlainText(tc.in); got != tc.want {
			t.Errorf("PlainText(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
