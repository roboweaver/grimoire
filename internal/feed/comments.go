package feed

import (
	"io"
	"time"
)

// CommentChannel is a site or post comment feed.
type CommentChannel struct {
	Title, Link, Description, Language, SelfURL string
	Updated                                     time.Time
	Items                                       []CommentItem
}

// CommentItem is one comment. Content is HTML (already sanitized by the
// caller, or the protected-comments placeholder); the RSS description is its
// PlainText. The model has no email, IP or agent field by design.
type CommentItem struct {
	Title, Link, GUID, Creator string
	Published                  time.Time
	Content                    string
}

// WriteCommentsRSS2 writes c as an RSS 2.0 comment feed.
func WriteCommentsRSS2(w io.Writer, c CommentChannel) error {
	ch := newRSSChannel(c.Title, c.Link, c.Description, c.Language, c.SelfURL, c.Updated)
	for _, it := range c.Items {
		ri := rssItem{
			Title:          cleanXML(it.Title),
			Link:           cleanXML(it.Link),
			Creator:        cleanXML(it.Creator),
			PubDate:        rssTime(it.Published),
			Description:    cd(PlainText(it.Content)),
			ContentEncoded: cd(it.Content),
		}
		if it.GUID != "" {
			ri.GUID = &rssGUID{IsPermaLink: "false", Value: cleanXML(it.GUID)}
		}
		ch.Items = append(ch.Items, ri)
	}
	return encode(w, newRSSDoc(ch))
}

// WriteCommentsAtom writes c as an Atom 1.0 comment feed.
func WriteCommentsAtom(w io.Writer, c CommentChannel) error {
	d := newAtomDoc(c.Title, c.Link, c.Description, c.Language, c.SelfURL, c.Updated)
	for _, it := range c.Items {
		d.Entries = append(d.Entries, atomEntry{
			Author:    atomAuthor{Name: cleanXML(it.Creator)},
			Title:     atomText{Type: "text", Value: cleanXML(it.Title)},
			Link:      atomLink{Rel: "alternate", Type: "text/html", Href: cleanXML(it.Link)},
			ID:        cleanXML(it.GUID),
			Updated:   atomTime(it.Published),
			Published: atomTime(it.Published),
			Content:   atomHTML(it.Link, it.Content),
		})
	}
	return encode(w, d)
}
