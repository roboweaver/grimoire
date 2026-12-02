package web

import (
	"net/http"
	"slices"
	"strings"
)

// restArg is one documented request parameter of an endpoint: the keys of a
// WordPress route "args" entry (type, default, enum, ...).
type restArg map[string]any

// restEndpoint is one method group of a route and its parameters.
type restEndpoint struct {
	Methods []string       `json:"methods"`
	Args    map[string]any `json:"args"`
}

// restOptionsRoute describes one route for OPTIONS (Req 9): its method groups
// and the schema table that also filters the route's responses.
type restOptionsRoute struct {
	Endpoints []restEndpoint
	Schema    restSchemaDef
}

func (rt restOptionsRoute) methods() []string {
	var out []string
	for _, ep := range rt.Endpoints {
		out = append(out, ep.Methods...)
	}
	return out
}

// restSchemaJSON prints a schema table as a draft-04 JSON Schema (Req 9.2).
func restSchemaJSON(def restSchemaDef) map[string]any {
	props := make(map[string]any, len(def.Props))
	for _, p := range def.Props {
		ctxs := make([]string, 0, len(p.Contexts))
		for _, c := range p.Contexts {
			ctxs = append(ctxs, string(c))
		}
		prop := map[string]any{
			"description": p.Description,
			"type":        p.Type,
			"context":     ctxs,
		}
		if p.ReadOnly {
			prop["readonly"] = true
		}
		if len(p.Enum) > 0 {
			prop["enum"] = p.Enum
		}
		if p.Format != "" {
			prop["format"] = p.Format
		}
		props[p.Name] = prop
	}
	return map[string]any{
		"$schema":    "http://json-schema.org/draft-04/schema#",
		"title":      def.Title,
		"type":       "object",
		"properties": props,
	}
}

// restOptionsHandler answers OPTIONS for one route: the Allow header (the
// route's methods plus OPTIONS) and {namespace, methods, endpoints, schema}.
// It needs no authentication (Req 9.4) and adds no CORS headers (Req 9.6).
func (s *Server) restOptionsHandler(rt restOptionsRoute) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		methods := rt.methods()
		w.Header().Set("Allow", strings.Join(append(append([]string{}, methods...), http.MethodOptions), ", "))
		_ = writeRESTResponse(w, r, http.StatusOK, map[string]any{
			"namespace": "wp/v2",
			"methods":   methods,
			"endpoints": rt.Endpoints,
			"schema":    restSchemaJSON(rt.Schema),
		})
	}
}

// optional marks a parameter not required, as WordPress prints every query
// parameter of these routes.
func (a restArg) optional() restArg {
	a["required"] = false
	return a
}

func restContextArg(allowed ...restCtx) restArg {
	enum := make([]string, 0, len(allowed))
	for _, c := range allowed {
		enum = append(enum, string(c))
	}
	return restArg{
		"description": "Scope under which the request is made; determines fields present in response.",
		"type":        "string",
		"default":     "view",
		"enum":        enum,
	}.optional()
}

func restPathArg(desc string) restArg {
	return restArg{"description": desc, "type": "string"}.optional()
}

func getEndpoint(args map[string]any) []restEndpoint {
	return []restEndpoint{{Methods: []string{http.MethodGet}, Args: args}}
}

// restSiteOptions are the OPTIONS descriptions of the descriptor routes.
func restSiteOptions() map[string]restOptionsRoute {
	ctx := map[string]any{"context": restContextArg(allRESTContexts...)}
	with := func(name string, a restArg) map[string]any {
		return map[string]any{"context": ctx["context"], name: a}
	}
	return map[string]restOptionsRoute{
		"types":      {getEndpoint(ctx), schemaType},
		"type":       {getEndpoint(with("type", restPathArg("An alphanumeric identifier for the post type."))), schemaType},
		"taxonomies": {getEndpoint(with("type", restPathArg("Limit results to taxonomies associated with a specific post type."))), schemaTaxonomy},
		"taxonomy":   {getEndpoint(with("taxonomy", restPathArg("An alphanumeric identifier for the taxonomy."))), schemaTaxonomy},
		"statuses":   {getEndpoint(ctx), schemaStatus},
		"status":     {getEndpoint(with("status", restPathArg("An alphanumeric identifier for the status."))), schemaStatus},
	}
}

// restSettingsOptions describes /settings: GET with no parameters, and the
// write group taking each setting as a body argument.
func restSettingsOptions() restOptionsRoute {
	args := make(map[string]any, len(schemaSettings.Props))
	for _, p := range schemaSettings.Props {
		args[p.Name] = restArg{"description": p.Description, "type": p.Type}.optional()
	}
	return restOptionsRoute{
		Endpoints: []restEndpoint{
			{Methods: []string{http.MethodGet}, Args: map[string]any{}},
			{Methods: []string{http.MethodPost, http.MethodPut, http.MethodPatch}, Args: args},
		},
		Schema: schemaSettings,
	}
}

// restSearchOptions describes /search (Req 7.1). per_page documents the
// clamp: out-of-range values are clamped, not rejected (Open question 5).
func (s *Server) restSearchOptions() restOptionsRoute {
	subtypes := append(s.restSearch.PostSubtypes(), s.restSearch.TermSubtypes()...)
	idList := func(desc string) restArg {
		return restArg{"description": desc, "type": "array", "items": map[string]any{"type": "integer"}, "default": []int{}}.optional()
	}
	schema := schemaSearchResult
	schema.Props = append([]restProp(nil), schema.Props...)
	for i := range schema.Props {
		if schema.Props[i].Name == "subtype" {
			schema.Props[i].Enum = subtypes
		}
	}
	return restOptionsRoute{
		Endpoints: getEndpoint(map[string]any{
			"context":  restContextArg(restCtxView, restCtxEmbed),
			"page":     restArg{"description": "Current page of the collection.", "type": "integer", "default": 1, "minimum": 1}.optional(),
			"per_page": restArg{"description": "Maximum number of items to be returned in result set.", "type": "integer", "default": 10, "minimum": 1, "maximum": s.restPerPageMax}.optional(),
			"search":   restArg{"description": "Limit results to those matching a string.", "type": "string"}.optional(),
			"type":     restArg{"description": "Limit results to items of an object type.", "type": "string", "default": "post", "enum": []string{"post", "term", "post-format"}}.optional(),
			"subtype": restArg{
				"description": "Limit results to items of one or more object subtypes.",
				"type":        "array",
				"items":       map[string]any{"type": "string", "enum": append(slices.Clone(subtypes), "any")},
				"default":     "any",
			}.optional(),
			"exclude": idList("Ensure result set excludes specific IDs."),
			"include": idList("Limit result set to specific IDs."),
		}),
		Schema: schema,
	}
}
