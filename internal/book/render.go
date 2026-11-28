package book

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"io"
)

//go:embed templates
var templateFS embed.FS

// Kind selects a book's palette and template set. The provider ships two palettes and two
// template families; nothing else is renderable.
type Kind string

const (
	Kind1 Kind = "book1"
	Kind2 Kind = "book2"
)

// ErrUnknownKind is returned for a Kind that is neither book.
var ErrUnknownKind = fmt.Errorf("book: unknown kind")

// templateFuncs is deliberately one function long.
//
// html/template has no numeric range, and the tracker templates need to emit N blank rows.
// The alternative -- building a slice of N empty structs in Go and handing it to the template
// -- puts presentation padding into the render model, where a later reader has to work out
// whether those empty rows mean "no data" or "a form". Keeping it here says plainly that the
// blanks are a form.
//
// Nothing else belongs in this map. A template function that formatted, rounded or defaulted
// a value would put a data decision somewhere no test looks.
var templateFuncs = template.FuncMap{
	"parentRecipeMethod":   parentRecipeMethod,
	"parentRecipeTags":     parentRecipeTags,
	"heldStageScope":       heldStageScope,
	"heldComparisonStages": heldComparisonStages,
	"heldComparisonRows":   heldComparisonRows,
	// rows returns a slice of length n purely so a template can iterate it. The values are
	// never read.
	"rows": func(n int) []struct{} {
		if n < 0 {
			return nil
		}
		return make([]struct{}, n)
	},
	// coverArt looks up one of the twelve embedded decorative illustrations by name (see
	// coverart.go). This is a template function rather than a lookup through a renderContext
	// field, because html/template's `$` is reset to the argument of every {{template}}
	// invocation ("no dynamic scoping" -- see text/template's exec.go, walkTemplate), and
	// Book2's block templates are invoked with the Book2 value itself as their dot (body.html's
	// `{{ template "B2-COVER-01" $b }}`), not with the render context. So a hypothetical
	// `{{ index $.CoverArt "x" }}` inside a Book2 block template resolves $ to Book2, not to
	// renderContext, and fails at execution time with "can't evaluate field CoverArt in type
	// book.Book2" -- confirmed by hand before writing this comment, not assumed. renderContext
	// carried a CoverArt field for exactly that broken access pattern once; it was never read by
	// any template and was deleted rather than left as a trap for a future editor. A closure
	// over the same package-level map sidesteps the scoping question entirely: it needs no dot
	// at all, so it works identically no matter which value a template happens to be invoked
	// with.
	"coverArt": func(key string) template.URL {
		v, ok := coverArt[key]
		if !ok {
			panic("book: no cover art named " + key)
		}
		return v
	},
}

type renderContext struct {
	Metadata  Metadata
	BookClass string
	CSS       template.CSS
	FontFaces template.CSS
	Watermark template.URL
	Data      any
}

// RenderHTML writes one book as a standalone HTML document. The output is both the reviewer
// preview and the source chromedp prints, so there is exactly one rendering of a book and no
// way for preview and print to disagree.
func RenderHTML(w io.Writer, kind Kind, meta Metadata, data any) error {
	parentData, err := parentLegacySafety(data)
	if err != nil {
		return err
	}
	var out bytes.Buffer
	if err := renderBookHTML(&out, kind, meta, parentLegacyIngredients(parentLegacyTargets(parentLegacyContext(parentData)), meta.Language)); err != nil {
		return err
	}
	return renderParentLegacy(w, out.Bytes(), data)
}

func renderBookHTML(w io.Writer, kind Kind, meta Metadata, data any) error {
	if kind != Kind1 && kind != Kind2 {
		return fmt.Errorf("book: %q: %w", kind, ErrUnknownKind)
	}

	css, err := templateFS.ReadFile("templates/tokens.css")
	if err != nil {
		return fmt.Errorf("book: read tokens: %w", err)
	}

	t, err := template.New("base.html").Funcs(templateFuncs).ParseFS(templateFS,
		"templates/base.html",
		fmt.Sprintf("templates/%s/*.html", kind))
	if err != nil {
		return fmt.Errorf("book: parse %s templates: %w", kind, err)
	}

	// template.CSS marks the stylesheet as trusted so html/template does not escape it.
	// Safe because it is an embedded file in this repository, never anything from the
	// database or a request.
	ctx := renderContext{
		Metadata:  meta,
		BookClass: string(kind),
		CSS:       template.CSS(css),
		FontFaces: fontFacesCSS,
		Watermark: watermarkDataURI,
		Data:      data,
	}
	if err := t.ExecuteTemplate(w, "base.html", ctx); err != nil {
		return fmt.Errorf("book: render %s: %w", kind, err)
	}
	return nil
}
