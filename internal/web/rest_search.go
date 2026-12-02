package web

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/roboweaver/grimoire/internal/content"
	"github.com/roboweaver/grimoire/internal/domain"
)

var ctxVEm = []restCtx{restCtxView, restCtxEmbed}

// schemaSearchResult is the Search schema (class-wp-rest-search-controller.php).
// The type and subtype enums are filled in per request by OPTIONS.
var schemaSearchResult = restSchemaDef{Title: "search-result", Props: []restProp{
	{Name: "id", Type: "integer", Description: "Unique identifier for the object.", Contexts: ctxVEm, ReadOnly: true},
	{Name: "title", Type: "string", Description: "The title for the object.", Contexts: ctxVEm, ReadOnly: true},
	{Name: "url", Type: "string", Format: "uri", Description: "URL to the object.", Contexts: ctxVEm, ReadOnly: true},
	{Name: "type", Type: "string", Description: "Object type.", Contexts: ctxVEm, ReadOnly: true, Enum: []string{"post", "term", "post-format"}},
	{Name: "subtype", Type: "string", Description: "Object subtype.", Contexts: ctxVEm, ReadOnly: true},
}}

// registerRESTSearch mounts GET /search when the search service is wired.
func (s *Server) registerRESTSearch(r chi.Router) {
	if s.restSearch == nil {
		return
	}
	r.Method(http.MethodGet, "/search", s.handleRESTSearch())
	r.Method(http.MethodOptions, "/search", s.restOptionsHandler(s.restSearchOptions()))
}

// restIDList parses an integer id list given as comma-separated values, a
// repeated parameter, or both. ok is false when an item is not an integer.
func restIDList(r *http.Request, name string) (ids []int64, ok bool) {
	for _, v := range r.URL.Query()[name] {
		for _, f := range strings.Split(v, ",") {
			f = strings.TrimSpace(f)
			if f == "" {
				continue
			}
			n, err := strconv.ParseInt(f, 10, 64)
			if err != nil {
				return nil, false
			}
			ids = append(ids, n)
		}
	}
	return ids, true
}

// restSubtypes reads a comma-separated or repeated subtype parameter.
func restSubtypes(r *http.Request) []string {
	var out []string
	for _, v := range r.URL.Query()["subtype"] {
		for _, f := range strings.Split(v, ",") {
			if f = strings.TrimSpace(f); f != "" {
				out = append(out, f)
			}
		}
	}
	return out
}

// setRESTLinkHeaders adds the RFC 8288 prev and next Link headers of a
// collection (Req 7.10): the request URL with only page changed.
func setRESTLinkHeaders(w http.ResponseWriter, r *http.Request, page, totalPages int) {
	pageURL := func(p int) string {
		q := r.URL.Query()
		q.Set("page", strconv.Itoa(p))
		u := url.URL{Path: r.URL.Path, RawQuery: q.Encode()}
		return restAbs(r, u.String())
	}
	if page > 1 && totalPages > 0 {
		w.Header().Add("Link", "<"+pageURL(min(page-1, totalPages))+`>; rel="prev"`)
	}
	if page < totalPages {
		w.Header().Add("Link", "<"+pageURL(page+1)+`>; rel="next"`)
	}
}

// handleRESTSearch serves GET .../search (Req 7-8).
func (s *Server) handleRESTSearch() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, ok := parseRESTContext(w, r, restCtxView, restCtxEmbed)
		if !ok {
			return
		}
		q := r.URL.Query()
		kind := q.Get("type")
		if kind == "" {
			kind = "post"
		}
		if kind != "post" && kind != "term" && kind != "post-format" {
			writeRESTError(w, http.StatusBadRequest, "rest_invalid_param", "Invalid parameter(s): type")
			return
		}
		subtypes := restSubtypes(r)
		valid := map[string][]string{"post": s.restSearch.PostSubtypes(), "term": s.restSearch.TermSubtypes()}[kind]
		if kind != "post-format" {
			for _, st := range subtypes {
				if st != "any" && !slices.Contains(valid, st) {
					writeRESTError(w, http.StatusBadRequest, "rest_invalid_param", "Invalid parameter(s): subtype")
					return
				}
			}
		}
		include, okInc := restIDList(r, "include")
		exclude, okExc := restIDList(r, "exclude")
		if !okInc || !okExc {
			param := "include"
			if okInc {
				param = "exclude"
			}
			writeRESTError(w, http.StatusBadRequest, "rest_invalid_param", "Invalid parameter(s): "+param)
			return
		}
		paging := parseRESTPaging(r, s.restPerPageMax)

		var (
			items []map[string]any
			total int
			err   error
		)
		switch kind {
		case "post":
			items, total, err = s.searchPostItems(r, subtypes, include, exclude, paging)
		case "term":
			items, total, err = s.searchTermItems(r, subtypes, include, exclude, paging)
		}
		if err != nil {
			s.log.Error("rest search", "method", r.Method, "path", r.URL.Path, "err", err)
			writeRESTError(w, http.StatusInternalServerError, "rest_search_failed", "The search could not be completed.")
			return
		}
		totalPages := 0
		if total > 0 {
			totalPages = (total + paging.PerPage - 1) / paging.PerPage
			if paging.Page > totalPages {
				writeRESTError(w, http.StatusBadRequest, "rest_search_invalid_page_number", "The page number requested is larger than the number of pages available.")
				return
			}
		}
		out := make([]any, 0, len(items))
		for _, it := range items {
			obj := filterRESTContext(schemaSearchResult, ctx, it)
			obj["_links"] = it["_links"]
			out = append(out, filterRESTFields(r, obj))
		}
		setRESTPaginationHeaders(w, total, paging.PerPage)
		setRESTLinkHeaders(w, r, paging.Page, totalPages)
		_ = writeRESTResponse(w, r, http.StatusOK, out)
	}
}

// searchLinks builds the _links of one result (Req 7.9, 8.5). self is
// embeddable; no _embedded object is produced (Open question 9).
func searchLinks(r *http.Request, self, about string) restLinks {
	return newRESTLinks().
		addEmbeddable("self", restAbs(r, self)).
		add("about", restAbs(r, about)).
		add("collection", restAbs(r, "/wp-json/wp/v2/search")).links
}

func (s *Server) searchPostItems(r *http.Request, subtypes []string, include, exclude []int64, paging restPaging) ([]map[string]any, int, error) {
	_, authed := PrincipalFrom(r.Context())
	rows, total, err := s.restSearch.SearchPosts(r.Context(), content.PostSearchInput{
		Search:        r.URL.Query().Get("search"),
		Subtypes:      subtypes,
		Include:       include,
		Exclude:       exclude,
		Authenticated: authed,
		Limit:         paging.Limit,
		Offset:        paging.Offset,
	})
	if err != nil {
		return nil, 0, err
	}
	hiers := map[string]*content.PageHierarchy{}
	items := make([]map[string]any, 0, len(rows))
	for _, p := range rows {
		items = append(items, map[string]any{
			"id":      p.ID,
			"title":   p.Title,
			"url":     s.searchPostURL(r, p, hiers),
			"type":    "post",
			"subtype": p.Type,
			"_links": searchLinks(r,
				"/wp-json/wp/v2"+s.restPostRoute(p.Type)+"/"+strconv.FormatInt(p.ID, 10),
				"/wp-json/wp/v2/types/"+p.Type),
		})
	}
	return items, total, nil
}

// searchPostURL is the absolute canonical URL of a result row, built by the
// same RESTMapper logic as the item routes (Req 7.8).
func (s *Server) searchPostURL(r *http.Request, p domain.Post, hiers map[string]*content.PageHierarchy) string {
	if p.Type != "post" && p.Type != "page" {
		if pt, ok := s.registry.PostType(p.Type); ok {
			hier, seen := hiers[p.Type]
			if !seen {
				var err error
				if hier, err = s.restHierarchy(r, p.Type); err != nil {
					s.log.Error("rest search hierarchy", "type", p.Type, "err", err)
					hier = nil
				}
				hiers[p.Type] = hier
			}
			ancestry := []string{p.Slug}
			if hier != nil {
				if a := hier.Ancestry(p.ID); a != nil {
					ancestry = a
				}
			}
			return restAbs(r, s.restMapper.CustomPostLink(pt, p, ancestry))
		}
	}
	return restAbs(r, s.restMapper.PostLink(r.Context(), p))
}

func (s *Server) searchTermItems(r *http.Request, subtypes []string, include, exclude []int64, paging restPaging) ([]map[string]any, int, error) {
	rows, total, err := s.restSearch.SearchTerms(r.Context(), content.TermSearchInput{
		Search:   r.URL.Query().Get("search"),
		Subtypes: subtypes,
		Include:  include,
		Exclude:  exclude,
		Limit:    paging.Limit,
		Offset:   paging.Offset,
	})
	if err != nil {
		return nil, 0, err
	}
	graphs := map[string]*content.TermHierarchy{}
	items := make([]map[string]any, 0, len(rows))
	for _, t := range rows {
		hier, seen := graphs[t.Taxonomy]
		if !seen {
			hier = s.restTermGraph(r, t.Taxonomy)
			graphs[t.Taxonomy] = hier
		}
		items = append(items, map[string]any{
			"id":      t.ID,
			"title":   t.Name,
			"url":     s.restTermLink(r, t, hier),
			"type":    "term",
			"subtype": t.Taxonomy,
			"_links": searchLinks(r,
				"/wp-json/wp/v2"+s.restTermRoute(t.Taxonomy)+"/"+strconv.FormatInt(t.ID, 10),
				"/wp-json/wp/v2/taxonomies/"+t.Taxonomy),
		})
	}
	return items, total, nil
}

// restTermRoute returns the collection route segment of a taxonomy:
// "/categories", "/tags", or "/"+rest_base for a registered taxonomy.
func (s *Server) restTermRoute(taxonomy string) string {
	if tx, ok := s.registry.Taxonomy(taxonomy); ok && tx.RESTBase != "" {
		return "/" + tx.RESTBase
	}
	coll, _ := restTermBase(taxonomy)
	return coll
}
