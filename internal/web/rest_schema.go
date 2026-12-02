package web

// restProp is one property of a REST resource schema (Req 1.3). The schema
// tables are the single source for context filtering; PR 3 prints the same
// tables for OPTIONS.
type restProp struct {
	Name        string
	Type        any // "string" | "boolean" | "integer" | "object" | "array" | []string{...}
	Description string
	Contexts    []restCtx
	ReadOnly    bool
	Enum        []string // optional
	Format      string   // optional ("uri", "email")
}

// restSchemaDef is the property table of one REST resource.
type restSchemaDef struct {
	Title string
	Props []restProp
}

// filterRESTContext keeps only the properties of obj whose schema contexts
// include ctx (Req 1.3). Keys the schema does not name are dropped; callers
// attach _links afterwards.
func filterRESTContext(def restSchemaDef, ctx restCtx, obj map[string]any) map[string]any {
	out := make(map[string]any, len(def.Props))
	for _, p := range def.Props {
		if !p.inContext(ctx) {
			continue
		}
		if v, ok := obj[p.Name]; ok {
			out[p.Name] = v
		}
	}
	return out
}

func (p restProp) inContext(ctx restCtx) bool {
	for _, c := range p.Contexts {
		if c == ctx {
			return true
		}
	}
	return false
}

// restSchemas lists every schema table, for the "every property has a
// context" invariant test.
func restSchemas() []restSchemaDef {
	return []restSchemaDef{schemaType, schemaTaxonomy, schemaStatus, schemaSettings}
}
