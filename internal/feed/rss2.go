package feed

import (
	"encoding/xml"
	"io"
	"strconv"
	"time"
)

// Channel is a site or archive feed.
type Channel struct {
	Title, Link, Description, Language, SelfURL string
	Updated                                     time.Time
	Items                                       []Item
}

// Item is one post. Summary and Content are HTML and are written as CDATA.
type Item struct {
	Title, Link, GUID, Creator, AuthorURL string
	Published, Updated                    time.Time
	Categories                            []string
	Summary, Content                      string
	CommentsURL, CommentFeedURL           string
	CommentCount                          int
	HasReplies                            bool
	Enclosures                            []Enclosure
}

// Enclosure is a media attachment.
type Enclosure struct {
	URL    string
	Length int64
	Type   string
}

type rssDoc struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	Content string     `xml:"xmlns:content,attr"`
	WFW     string     `xml:"xmlns:wfw,attr"`
	DC      string     `xml:"xmlns:dc,attr"`
	Atom    string     `xml:"xmlns:atom,attr"`
	SY      string     `xml:"xmlns:sy,attr"`
	Slash   string     `xml:"xmlns:slash,attr"`
	Channel rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title           string      `xml:"title"`
	AtomLink        rssAtomLink `xml:"atom:link"`
	Link            string      `xml:"link"`
	Description     string      `xml:"description"`
	LastBuildDate   string      `xml:"lastBuildDate"`
	Language        string      `xml:"language,omitempty"`
	UpdatePeriod    string      `xml:"sy:updatePeriod"`
	UpdateFrequency string      `xml:"sy:updateFrequency"`
	Items           []rssItem   `xml:"item"`
}

type rssAtomLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
	Type string `xml:"type,attr"`
}

type rssItem struct {
	Title          string         `xml:"title"`
	Link           string         `xml:"link"`
	Comments       string         `xml:"comments,omitempty"`
	Creator        string         `xml:"dc:creator,omitempty"`
	PubDate        string         `xml:"pubDate"`
	Categories     []string       `xml:"category"`
	GUID           *rssGUID       `xml:"guid"`
	Description    *cdata         `xml:"description"`
	ContentEncoded *cdata         `xml:"content:encoded"`
	CommentRSS     string         `xml:"wfw:commentRss,omitempty"`
	SlashComments  *int           `xml:"slash:comments"`
	Enclosures     []rssEnclosure `xml:"enclosure"`
}

type rssGUID struct {
	IsPermaLink string `xml:"isPermaLink,attr"`
	Value       string `xml:",chardata"`
}

type rssEnclosure struct {
	URL    string `xml:"url,attr"`
	Length string `xml:"length,attr"`
	Type   string `xml:"type,attr"`
}

func newRSSDoc(ch rssChannel) rssDoc {
	return rssDoc{
		Version: "2.0",
		Content: "http://purl.org/rss/1.0/modules/content/",
		WFW:     "http://wellformedweb.org/CommentAPI/",
		DC:      "http://purl.org/dc/elements/1.1/",
		Atom:    "http://www.w3.org/2005/Atom",
		SY:      "http://purl.org/rss/1.0/modules/syndication/",
		Slash:   "http://purl.org/rss/1.0/modules/slash/",
		Channel: ch,
	}
}

func newRSSChannel(title, link, desc, lang, self string, updated time.Time) rssChannel {
	return rssChannel{
		Title:           cleanXML(title),
		AtomLink:        rssAtomLink{Href: cleanXML(self), Rel: "self", Type: "application/rss+xml"},
		Link:            cleanXML(link),
		Description:     cleanXML(desc),
		LastBuildDate:   rssTime(updated),
		Language:        cleanXML(lang),
		UpdatePeriod:    "hourly",
		UpdateFrequency: "1",
	}
}

// WriteRSS2 writes c as RSS 2.0. With fullText false, items carry description
// only; otherwise description and content:encoded (the summary when Content is
// empty, as core does).
func WriteRSS2(w io.Writer, c Channel, fullText bool) error {
	ch := newRSSChannel(c.Title, c.Link, c.Description, c.Language, c.SelfURL, c.Updated)
	for _, it := range c.Items {
		ri := rssItem{
			Title:       cleanXML(it.Title),
			Link:        cleanXML(it.Link),
			Creator:     cleanXML(it.Creator),
			PubDate:     rssTime(it.Published),
			Description: cd(it.Summary),
		}
		if it.GUID != "" {
			ri.GUID = &rssGUID{IsPermaLink: "false", Value: cleanXML(it.GUID)}
		}
		if it.HasReplies {
			ri.Comments = cleanXML(it.CommentsURL)
			if it.CommentFeedURL != "" {
				n := it.CommentCount
				ri.CommentRSS = cleanXML(it.CommentFeedURL)
				ri.SlashComments = &n
			}
		}
		for _, k := range it.Categories {
			ri.Categories = append(ri.Categories, cleanXML(k))
		}
		if fullText {
			body := it.Content
			if body == "" {
				body = it.Summary
			}
			ri.ContentEncoded = cd(body)
		}
		for _, e := range it.Enclosures {
			ri.Enclosures = append(ri.Enclosures, rssEnclosure{
				URL: cleanXML(e.URL), Length: strconv.FormatInt(e.Length, 10), Type: cleanXML(e.Type),
			})
		}
		ch.Items = append(ch.Items, ri)
	}
	return encode(w, newRSSDoc(ch))
}
