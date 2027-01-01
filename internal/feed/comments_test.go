package feed

import (
	"bytes"
	"strings"
	"testing"
)

func fixtureCommentChannel() CommentChannel {
	return CommentChannel{
		Title:       "Comments on: Hello",
		Link:        "https://example.test/hello/",
		Description: "Just another example site",
		Language:    "en-US",
		SelfURL:     "https://example.test/hello/feed/",
		Updated:     utc(2026, 11, 29, 17, 2, 15),
		Items: []CommentItem{{
			Title:     "By: Commenter",
			Link:      "https://example.test/hello/#comment-7",
			GUID:      "https://example.test/?p=1#comment-7",
			Creator:   "Commenter",
			Published: utc(2026, 9, 20, 20, 0, 0),
			Content:   "<p>Nice &amp; good</p>",
		}},
	}
}

func TestCommentsRSS2Golden(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteCommentsRSS2(&buf, fixtureCommentChannel()); err != nil {
		t.Fatal(err)
	}
	assertGolden(t, "comments_rss2.xml", buf.Bytes())
}

func TestCommentsAtomGolden(t *testing.T) {
	c := fixtureCommentChannel()
	c.SelfURL = "https://example.test/hello/feed/atom/"
	var buf bytes.Buffer
	if err := WriteCommentsAtom(&buf, c); err != nil {
		t.Fatal(err)
	}
	assertGolden(t, "comments_atom.xml", buf.Bytes())
}

func TestCommentsHostileContent(t *testing.T) {
	c := fixtureCommentChannel()
	c.Items[0].Content = "x ]]> <script>\x00</script>"
	c.Items[0].Creator = `a"<&`
	var r, a bytes.Buffer
	if err := WriteCommentsRSS2(&r, c); err != nil {
		t.Fatal(err)
	}
	if err := WriteCommentsAtom(&a, c); err != nil {
		t.Fatal(err)
	}
	canon(t, r.Bytes())
	canon(t, a.Bytes())
	if strings.Contains(r.String(), "x ]]> <") || strings.Contains(a.String(), "x ]]> <") {
		t.Fatal("CDATA can be closed early")
	}
}
