package render

import (
	"fmt"
	"html/template"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// baseTemplate and indexTemplate are required in every theme.
const (
	baseTemplate  = "base.tmpl"
	indexTemplate = "index.tmpl"
)

// hierarchy maps a requested render kind to the ordered list of content
// templates to try; the first one loaded in the theme wins (a WordPress-style
// template hierarchy subset).
var hierarchy = map[string][]string{
	"index":    {"index"},
	"single":   {"single", "singular", "index"},
	"page":     {"page", "singular", "single", "index"},
	"category": {"category", "archive", "index"},
	"tag":      {"tag", "archive", "index"},
	"author":   {"author", "archive", "index"},
	"date":     {"date", "archive", "index"},
	"archive":  {"archive", "index"},
	"home":     {"front-page", "home", "index"},
	"search":   {"search", "index"},
	"404":      {"404"},
	"login":    {"login"},
}

// templateFuncs are helper functions available to every parsed template.
var templateFuncs = template.FuncMap{
	"add": func(a, b int) int { return a + b },
	"sub": func(a, b int) int { return a - b },
}

// Engine holds the compiled templates for one theme, keyed by content-template
// name. Each entry has "base" and "content" defined so ExecuteTemplate("base")
// composes the page.
type Engine struct {
	templates map[string]*template.Template
}

// Load compiles the theme at themesDir/theme/templates. It requires base.tmpl
// and index.tmpl and returns an error naming any missing required file.
func Load(themesDir, theme string) (*Engine, error) {
	dir := filepath.Join(themesDir, theme, "templates")

	basePath := filepath.Join(dir, baseTemplate)
	if !fileExists(basePath) {
		return nil, fmt.Errorf("render: theme %q missing required %s", theme, baseTemplate)
	}
	if !fileExists(filepath.Join(dir, indexTemplate)) {
		return nil, fmt.Errorf("render: theme %q missing required %s", theme, indexTemplate)
	}

	e := &Engine{templates: make(map[string]*template.Template)}
	partials, err := filepath.Glob(filepath.Join(dir, "partials", "*.tmpl"))
	if err != nil {
		return nil, fmt.Errorf("render: load partials: %w", err)
	}
	sort.Strings(partials)
	reserved := map[string]bool{baseTemplate: true}
	for _, p := range partials {
		reserved[filepath.Base(p)] = true
	}
	var found []string
	for _, pattern := range []string{"*.tmpl", filepath.Join("*", "*.tmpl")} {
		matches, err := filepath.Glob(filepath.Join(dir, pattern))
		if err != nil {
			return nil, fmt.Errorf("render: discover templates: %w", err)
		}
		found = append(found, matches...)
	}
	sort.Strings(found)
	for _, contentPath := range found {
		rel, err := filepath.Rel(dir, contentPath)
		if err != nil {
			return nil, fmt.Errorf("render: discover %s: %w", contentPath, err)
		}
		rel = filepath.ToSlash(rel)
		if rel == baseTemplate || strings.HasPrefix(rel, "partials/") || !fileExists(contentPath) {
			continue
		}
		name := strings.TrimSuffix(rel, ".tmpl")
		if strings.Contains(rel, "/") && reserved[filepath.Base(contentPath)] {
			return nil, fmt.Errorf("render: %s collides with base.tmpl or a partial of the same base name", rel)
		}
		files := append([]string{basePath, contentPath}, partials...)
		tmpl, err := template.New(baseTemplate).Funcs(templateFuncs).ParseFiles(files...)
		if err != nil {
			return nil, fmt.Errorf("render: parse %s: %w", name, err)
		}
		e.templates[name] = tmpl
	}
	return e, nil
}

// Has reports whether the theme loaded a content template with this name (the
// path relative to templates/, without ".tmpl").
func (e *Engine) Has(name string) bool {
	_, ok := e.templates[name]
	return ok
}

// RenderFirst executes the first loaded template among candidates, then the
// kind's fixed fallback from the hierarchy, with data.
func (e *Engine) RenderFirst(w io.Writer, kind string, candidates []string, data any) error {
	fallback, ok := hierarchy[kind]
	if !ok {
		fallback = []string{"index"}
	}
	for _, list := range [][]string{candidates, fallback} {
		for _, name := range list {
			if tmpl, ok := e.templates[name]; ok {
				return tmpl.ExecuteTemplate(w, "base", data)
			}
		}
	}
	return fmt.Errorf("render: no template available for kind %q", kind)
}

// Render resolves kind through the template hierarchy to the first loaded
// template and executes its "base" definition with data.
func (e *Engine) Render(w io.Writer, kind string, data any) error {
	return e.RenderFirst(w, kind, nil, data)
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
