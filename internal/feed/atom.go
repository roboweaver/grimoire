package feed

import (
	"encoding/xml"
	"io"
	"strconv"
	"time"
)

type atomDoc struct {
	XMLName  xml.Name  `xml:"feed"`
	Xmlns    string    `xml:"xmlns,attr"`
	Lang     string    `xml:"xml:lang,attr,omitempty"`
	Thr      string    `xml:"xmlns:thr,attr"`
	Title    atomText  `xml:"title"`
	Subtitle *atomText `xml:"subtitle"`
	Updated  string    `xml:"updated"`
	Alt      atomLink
	ID       string `xml:"id"`
	Self     atomLink
	Entries  []atomEntry `xml:"entry"`
}

type atomText struct {
	Type  string `xml:"type,attr"`
	Value string `xml:",chardata"`
}

type atomLink struct {
	Rel   string `xml:"rel,attr"`
	Type  string `xml:"type,attr,omitempty"`
	Href  string `xml:"href,attr"`
	Count string `xml:"thr:count,attr,omitempty"`
	Len   string `xml:"length,attr,omitempty"`
}

// MarshalXML names every atomLink "link", so the struct fields that hold links
// carry no repeated xml tag.
func (l atomLink) MarshalXML(e *xml.Encoder, start xml.StartElement) error {
	type plain atomLink
	start.Name = xml.Name{Local: "link"}
	return e.EncodeElement(plain(l), start)
}

type atomAuthor struct {
	Name string `xml:"name"`
	URI  string `xml:"uri,omitempty"`
}

type atomCategory struct {
	Scheme string `xml:"scheme,attr"`
	Term   string `xml:"term,attr"`
}

type atomBody struct {
	Type string `xml:"type,attr"`
	Base string `xml:"xml:base,attr,omitempty"`
	Body string `xml:",cdata"`
}

type atomEntry struct {
	Author     atomAuthor `xml:"author"`
	Title      atomText   `xml:"title"`
	Link       atomLink
	ID         string         `xml:"id"`
	Updated    string         `xml:"updated"`
	Published  string         `xml:"published"`
	Categories []atomCategory `xml:"category"`
	Summary    *atomBody      `xml:"summary"`
	Content    *atomBody      `xml:"content"`
	Replies    []atomLink
	Total      *int `xml:"thr:total"`
	Enclosures []atomLink
}

func atomHTML(base, s string) *atomBody {
	c := cd(s)
	return &atomBody{Type: "html", Base: cleanXML(base), Body: c.S}
}

func newAtomDoc(title, link, desc, lang, self string, updated time.Time) atomDoc {
	d := atomDoc{
		Xmlns:   "http://www.w3.org/2005/Atom",
		Lang:    cleanXML(lang),
		Thr:     "http://purl.org/syndication/thread/1.0",
		Title:   atomText{Type: "text", Value: cleanXML(title)},
		Updated: atomTime(updated),
		Alt:     atomLink{Rel: "alternate", Type: "text/html", Href: cleanXML(link)},
		ID:      cleanXML(self),
		Self:    atomLink{Rel: "self", Type: "application/atom+xml", Href: cleanXML(self)},
	}
	if desc != "" {
		d.Subtitle = &atomText{Type: "text", Value: cleanXML(desc)}
	}
	return d
}

// WriteAtom writes c as Atom 1.0. With fullText false, entries carry summary
// only; otherwise summary and content (the summary when Content is empty).
func WriteAtom(w io.Writer, c Channel, fullText bool) error {
	d := newAtomDoc(c.Title, c.Link, c.Description, c.Language, c.SelfURL, c.Updated)
	for _, it := range c.Items {
		name := it.Creator
		if name == "" {
			name = c.Title
		}
		updated := it.Updated
		if updated.IsZero() {
			updated = it.Published
		}
		e := atomEntry{
			Author:    atomAuthor{Name: cleanXML(name), URI: cleanXML(it.AuthorURL)},
			Title:     atomText{Type: "text", Value: cleanXML(it.Title)},
			Link:      atomLink{Rel: "alternate", Type: "text/html", Href: cleanXML(it.Link)},
			ID:        cleanXML(it.GUID),
			Updated:   atomTime(updated),
			Published: atomTime(it.Published),
			Summary:   atomHTML("", it.Summary),
		}
		for _, k := range it.Categories {
			e.Categories = append(e.Categories, atomCategory{Scheme: cleanXML(c.Link), Term: cleanXML(k)})
		}
		if fullText {
			body := it.Content
			if body == "" {
				body = it.Summary
			}
			e.Content = atomHTML(it.Link, body)
		}
		if it.HasReplies {
			n := it.CommentCount
			cnt := strconv.Itoa(n)
			e.Replies = append(e.Replies, atomLink{Rel: "replies", Type: "text/html", Href: cleanXML(it.CommentsURL), Count: cnt})
			if it.CommentFeedURL != "" {
				e.Replies = append(e.Replies, atomLink{Rel: "replies", Type: "application/atom+xml", Href: cleanXML(it.CommentFeedURL), Count: cnt})
			}
			e.Total = &n
		}
		for _, en := range it.Enclosures {
			e.Enclosures = append(e.Enclosures, atomLink{
				Rel: "enclosure", Type: cleanXML(en.Type), Href: cleanXML(en.URL), Len: strconv.FormatInt(en.Length, 10),
			})
		}
		d.Entries = append(d.Entries, e)
	}
	return encode(w, d)
}
