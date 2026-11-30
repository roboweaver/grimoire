package web

import (
	"strings"
	"unicode/utf8"

	"github.com/roboweaver/grimoire/internal/auth"
	"github.com/roboweaver/grimoire/internal/registry"
)

// The fixed tables below are WordPress 6.x core values for the built-in post
// types, taxonomies and statuses (design "Built-in tables"). They are data,
// not logic, and change only when WordPress changes core. Label strings are
// WordPress's English defaults; no live site was captured (tasks 2.1b, 3.1b),
// so tests assert key sets and the values in design.md.

// restTypeDesc is one post type as the types endpoint describes it, before
// context filtering.
type restTypeDesc struct {
	Name         string
	Label        string
	RESTBase     string
	Hierarchical bool
	HasArchive   any // false or the archive slug
	Icon         any // nil prints null
	Taxonomies   []string
	Supports     []string
	EditCap      string // capability that gates edit context
	Viewable     bool
	ShowNavMenus bool
	Caps         map[string]any
	Labels       map[string]any
}

// restTaxDesc is one taxonomy as the taxonomies endpoint describes it.
type restTaxDesc struct {
	Name         string
	Label        string
	RESTBase     string
	Hierarchical bool
	Types        []string
	ShowCloud    bool
	Public       bool
	ShowAdminCol bool
	Labels       map[string]any
}

// restStatusDesc is one post status.
type restStatusDesc struct {
	Slug         string
	Name         string
	Public       bool
	Private      bool
	Protected    bool
	Queryable    bool
	ShowInList   bool
	DateFloating bool
}

// restStatuses is the status table, in WordPress order. trash is internal in
// WordPress; the REST controller appends it by hand, so it is listed last
// (Req 4.1). auto-draft and inherit are absent.
var restStatuses = []restStatusDesc{
	{Slug: "publish", Name: "Published", Public: true, Queryable: true, ShowInList: true},
	{Slug: "future", Name: "Scheduled", Protected: true, ShowInList: true},
	{Slug: "draft", Name: "Draft", Protected: true, ShowInList: true, DateFloating: true},
	{Slug: "pending", Name: "Pending", Protected: true, ShowInList: true, DateFloating: true},
	{Slug: "private", Name: "Private", Private: true, ShowInList: true},
	{Slug: "trash", Name: "Trash"},
}

// restBuiltinTypes is post, page and attachment in create_initial_post_types
// order.
var restBuiltinTypes = []restTypeDesc{
	{
		Name: "post", Label: "Posts", RESTBase: "posts",
		HasArchive: false, Icon: "dashicons-admin-post",
		Taxonomies: []string{"category", "post_tag"},
		Supports:   []string{"title", "editor", "author", "thumbnail", "excerpt", "trackbacks", "custom-fields", "comments", "revisions", "post-formats"},
		EditCap:    "edit_posts", Viewable: true, ShowNavMenus: true,
		Caps:   restTypeCaps("post", "posts", "edit_posts"),
		Labels: restTypeLabels("Posts", "Post", false),
	},
	{
		Name: "page", Label: "Pages", RESTBase: "pages", Hierarchical: true,
		HasArchive: false, Icon: "dashicons-admin-page",
		Supports: []string{"title", "editor", "author", "thumbnail", "page-attributes", "custom-fields", "comments", "revisions"},
		EditCap:  "edit_pages", Viewable: true, ShowNavMenus: true,
		Caps:   restTypeCaps("page", "pages", "edit_pages"),
		Labels: restTypeLabels("Pages", "Page", true),
	},
	{
		Name: "attachment", Label: "Media", RESTBase: "media",
		HasArchive: false, Icon: "dashicons-admin-media",
		Supports: []string{"title", "author", "comments"},
		EditCap:  "edit_posts", Viewable: true, ShowNavMenus: false,
		Caps:   restTypeCaps("post", "posts", "upload_files"),
		Labels: attachmentLabels(),
	},
}

// restBuiltinTaxonomies is category and post_tag. Their Types are completed
// at request time from the registry.
var restBuiltinTaxonomies = []restTaxDesc{
	{
		Name: "category", Label: "Categories", RESTBase: "categories", Hierarchical: true,
		Types: []string{"post"}, Public: true, ShowAdminCol: true,
		Labels: restTaxLabels("Categories", "Category", true),
	},
	{
		Name: "post_tag", Label: "Tags", RESTBase: "tags",
		Types: []string{"post"}, ShowCloud: true, Public: true, ShowAdminCol: true,
		Labels: restTaxLabels("Tags", "Tag", false),
	},
}

// restTypeCaps builds the WordPress capability object for a capability type
// (singular, plural). create is the capability that create_posts maps to.
func restTypeCaps(singular, plural, create string) map[string]any {
	return map[string]any{
		"edit_post":              "edit_" + singular,
		"read_post":              "read_" + singular,
		"delete_post":            "delete_" + singular,
		"edit_posts":             "edit_" + plural,
		"edit_others_posts":      "edit_others_" + plural,
		"delete_posts":           "delete_" + plural,
		"publish_posts":          "publish_" + plural,
		"read_private_posts":     "read_private_" + plural,
		"read":                   "read",
		"delete_private_posts":   "delete_private_" + plural,
		"delete_published_posts": "delete_published_" + plural,
		"delete_others_posts":    "delete_others_" + plural,
		"edit_private_posts":     "edit_private_" + plural,
		"edit_published_posts":   "edit_published_" + plural,
		"create_posts":           create,
	}
}

// restTypeLabels is WordPress's default label set for a post type. A custom
// type registered with only a name gets the generic "Post"/"Page" strings for
// everything but name, singular_name, menu_name and name_admin_bar, so
// registered types reuse this with the generic words.
func restTypeLabels(name, singular string, hierarchical bool) map[string]any {
	word, words := "post", "posts"
	if hierarchical {
		word, words = "page", "pages"
	}
	title, titles := "Post", "Posts"
	if hierarchical {
		title, titles = "Page", "Pages"
	}
	var parent any
	if hierarchical {
		parent = "Parent Page:"
	}
	return map[string]any{
		"name":                     name,
		"singular_name":            singular,
		"add_new":                  "Add New",
		"add_new_item":             "Add New " + title,
		"edit_item":                "Edit " + title,
		"new_item":                 "New " + title,
		"view_item":                "View " + title,
		"view_items":               "View " + titles,
		"search_items":             "Search " + titles,
		"not_found":                "No " + words + " found.",
		"not_found_in_trash":       "No " + words + " found in Trash.",
		"parent_item_colon":        parent,
		"all_items":                "All " + titles,
		"archives":                 title + " Archives",
		"attributes":               title + " Attributes",
		"insert_into_item":         "Insert into " + word,
		"uploaded_to_this_item":    "Uploaded to this " + word,
		"featured_image":           "Featured image",
		"set_featured_image":       "Set featured image",
		"remove_featured_image":    "Remove featured image",
		"use_featured_image":       "Use as featured image",
		"filter_items_list":        "Filter " + words + " list",
		"filter_by_date":           "Filter by date",
		"items_list_navigation":    titles + " list navigation",
		"items_list":               titles + " list",
		"item_published":           title + " published.",
		"item_published_privately": title + " published privately.",
		"item_reverted_to_draft":   title + " reverted to draft.",
		"item_trashed":             title + " trashed.",
		"item_scheduled":           title + " scheduled.",
		"item_updated":             title + " updated.",
		"item_link":                title + " Link",
		"item_link_description":    "A link to a " + word + ".",
		"menu_name":                name,
		"name_admin_bar":           singular,
	}
}

// attachmentLabels is the label set create_initial_post_types gives
// attachment, over the non-hierarchical defaults.
func attachmentLabels() map[string]any {
	l := restTypeLabels("Media", "Post", false)
	l["add_new"] = "Add Media File"
	l["add_new_item"] = "Add Media File"
	l["new_item"] = "Add Media File"
	l["edit_item"] = "Edit Media"
	l["view_item"] = "View Attachment Page"
	l["view_items"] = "View Attachment Pages"
	l["search_items"] = "Search Media"
	l["not_found"] = "No media files found."
	l["not_found_in_trash"] = "No media files found in Trash."
	l["all_items"] = "Media"
	l["attributes"] = "Attachment Attributes"
	l["name_admin_bar"] = "Add Media File"
	return l
}

// restTaxLabels is WordPress's default label set for a taxonomy. The
// hierarchical set follows category, the flat set follows post_tag; registered
// taxonomies reuse them with name and singular_name from their heading.
func restTaxLabels(name, singular string, hierarchical bool) map[string]any {
	lower := strings.ToLower(name)
	lowerOne := strings.ToLower(singular)
	l := map[string]any{
		"name":                  name,
		"singular_name":         singular,
		"search_items":          "Search " + name,
		"all_items":             "All " + name,
		"edit_item":             "Edit " + singular,
		"view_item":             "View " + singular,
		"update_item":           "Update " + singular,
		"add_new_item":          "Add New " + singular,
		"new_item_name":         "New " + singular + " Name",
		"not_found":             "No " + lower + " found.",
		"no_terms":              "No " + lower,
		"items_list_navigation": name + " list navigation",
		"items_list":            name + " list",
		"most_used":             "Most Used",
		"back_to_items":         "\u2190 Go to " + name,
		"item_link":             singular + " Link",
		"item_link_description": "A link to a " + lowerOne + ".",
		"menu_name":             name,
		"name_admin_bar":        lowerOne,
	}
	if hierarchical {
		l["popular_items"] = nil
		l["parent_item"] = "Parent " + singular
		l["parent_item_colon"] = "Parent " + singular + ":"
		l["separate_items_with_commas"] = nil
		l["add_or_remove_items"] = nil
		l["choose_from_most_used"] = nil
		l["filter_by_item"] = "Filter by " + lowerOne
	} else {
		l["popular_items"] = "Popular " + name
		l["parent_item"] = nil
		l["parent_item_colon"] = nil
		l["separate_items_with_commas"] = "Separate " + lower + " with commas"
		l["add_or_remove_items"] = "Add or remove " + lower
		l["choose_from_most_used"] = "Choose from the most used " + lower
		l["filter_by_item"] = nil
	}
	return l
}

// taxonomyHeading turns a taxonomy name into a heading: '-' and '_' become
// spaces and the first rune is upper-cased, the rule PostType.Heading uses
// (registry.Taxonomy has no Heading).
func taxonomyHeading(name string) string {
	s := strings.NewReplacer("-", " ", "_", " ").Replace(name)
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 {
		return s
	}
	return strings.ToUpper(string(r)) + s[n:]
}

// registeredTypeDesc derives a restTypeDesc for a registry post type (design
// "Derived values for registered types"). taxonomies lists the effective
// taxonomy names attached to it.
func registeredTypeDesc(pt registry.PostType) restTypeDesc {
	heading := pt.Heading()
	supports := []string{"title", "editor", "author", "excerpt", "comments", "revisions"}
	if pt.Hierarchical {
		supports = append(supports, "page-attributes")
	}
	var archive any = false
	if pt.HasArchive() {
		archive = pt.ArchiveSlug
	}
	suffix := auth.CapabilitySuffix(pt.CapabilityType)
	singular := pt.CapabilityType
	if singular == "" {
		singular = "post"
	}
	labels := restTypeLabels(heading, heading, pt.Hierarchical)
	return restTypeDesc{
		Name: pt.Name, Label: heading, RESTBase: pt.RESTBase,
		Hierarchical: pt.Hierarchical, HasArchive: archive, Icon: nil,
		Taxonomies: append([]string{}, pt.Taxonomies...),
		Supports:   supports,
		EditCap:    "edit_" + suffix,
		Viewable:   pt.Public, ShowNavMenus: pt.Public,
		Caps:   restTypeCaps(singular, suffix, "edit_"+suffix),
		Labels: labels,
	}
}

// registeredTaxDesc derives a restTaxDesc for a registry taxonomy.
func registeredTaxDesc(t registry.Taxonomy) restTaxDesc {
	heading := taxonomyHeading(t.Name)
	return restTaxDesc{
		Name: t.Name, Label: heading, RESTBase: t.RESTBase,
		Hierarchical: t.Hierarchical, Types: append([]string{}, t.ObjectTypes...),
		Public: t.Public,
		Labels: restTaxLabels(heading, heading, t.Hierarchical),
	}
}
