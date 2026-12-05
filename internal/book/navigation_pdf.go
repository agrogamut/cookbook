package book

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/madamgy/recipie/internal/bookdocx"
)

const navigationMaxJSON = 32 << 20

var navigationMeasureSlots = make(chan struct{}, 1)

type navigationLimitedBuffer struct {
	data  bytes.Buffer
	limit int
}

func (b *navigationLimitedBuffer) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.data.Len() {
		return 0, fmt.Errorf("navigation measurement output exceeds its byte limit")
	}
	return b.data.Write(p)
}

func measureNavigationPDF(ctx context.Context, pdf []byte, nav navigationDocument) (navigationPages, error) {
	if len(pdf) > bookdocx.MaxPDFBytes || !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		return navigationPages{}, fmt.Errorf("navigation PDF is invalid or oversized")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	select {
	case navigationMeasureSlots <- struct{}{}:
		defer func() { <-navigationMeasureSlots }()
	case <-ctx.Done():
		return navigationPages{}, ctx.Err()
	}
	dir, err := os.MkdirTemp("", "book-navigation-")
	if err != nil {
		return navigationPages{}, fmt.Errorf("navigation directory: %w", err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "document.pdf")
	if err := os.WriteFile(path, pdf, 0600); err != nil {
		return navigationPages{}, fmt.Errorf("navigation PDF input: %w", err)
	}
	out, stderr := navigationLimitedBuffer{limit: navigationMaxJSON}, navigationLimitedBuffer{limit: 8 << 10}
	cmd := exec.CommandContext(ctx, "prlimit", "--as=1073741824", "--fsize=67108864", "--", "qpdf", "--json", path)
	cmd.Stdout, cmd.Stderr, cmd.WaitDelay = &out, &stderr, time.Second
	if err := cmd.Run(); err != nil {
		return navigationPages{}, fmt.Errorf("navigation PDF measurement: %w (%s)", err, stderr.data.String())
	}
	return navigationPagesFromJSON(out.data.Bytes(), nav)
}

func navigationPagesFromJSON(data []byte, nav navigationDocument) (navigationPages, error) {
	fail := func(message string) (navigationPages, error) {
		return navigationPages{}, fmt.Errorf("navigation PDF: %s", message)
	}
	if len(data) > navigationMaxJSON {
		return fail("object inventory exceeds its byte limit")
	}
	var doc struct {
		Version int
		Pages   []struct {
			Object       string
			PagePosFrom1 int
		}
		Qpdf []map[string]json.RawMessage
	}
	if err := json.Unmarshal(data, &doc); err != nil || doc.Version != 2 || len(doc.Qpdf) != 2 || len(doc.Pages) == 0 || len(doc.Pages) > navigationMaxPages {
		return fail("unsupported object inventory")
	}
	objects := map[string]any{}
	for key, raw := range doc.Qpdf[1] {
		var object struct{ Value any }
		if err := json.Unmarshal(raw, &object); err != nil {
			return fail("invalid object")
		}
		objects[strings.TrimPrefix(key, "obj:")] = object.Value
	}
	resolve := func(value any) (any, error) {
		for depth := 0; depth < 32; depth++ {
			ref, ok := value.(string)
			if !ok {
				return value, nil
			}
			next, exists := objects[ref]
			if !exists {
				return value, nil
			}
			value = next
		}
		return nil, fmt.Errorf("navigation PDF object reference depth exceeded")
	}
	dictionary := func(value any) (map[string]any, error) {
		value, err := resolve(value)
		if err != nil {
			return nil, err
		}
		dict, ok := value.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("navigation PDF dictionary is missing")
		}
		return dict, nil
	}
	trailer, err := dictionary(objects["trailer"])
	if err != nil {
		return navigationPages{}, err
	}
	root, err := dictionary(trailer["/Root"])
	if err != nil || root["/Type"] != "/Catalog" {
		return fail("catalog is missing")
	}
	destinations, err := dictionary(root["/Dests"])
	if err != nil {
		return fail("named destination catalog is missing or unsupported")
	}
	physical := map[string]int{}
	for i, page := range doc.Pages {
		if page.Object == "" || physical[page.Object] != 0 || page.PagePosFrom1 != i+1 {
			return fail("physical page inventory is ambiguous")
		}
		physical[page.Object] = i + 1
	}
	all := map[string]int{}
	for name, value := range destinations {
		value, err := resolve(value)
		if err != nil {
			return navigationPages{}, err
		}
		position, ok := value.([]any)
		if !ok || len(position) != 5 || position[1] != "/XYZ" {
			return fail("destination coordinates are missing or unsupported")
		}
		ref, ok := position[0].(string)
		if !ok || physical[ref] == 0 || !strings.HasPrefix(name, "/") || len(name) == 1 {
			return fail("named destination has no physical page")
		}
		for _, coordinate := range position[2:] {
			if coordinate != nil {
				if _, ok := coordinate.(float64); !ok {
					return fail("destination coordinate is invalid")
				}
			}
		}
		all[strings.TrimPrefix(name, "/")] = physical[ref]
	}
	linked := map[string]bool{}
	for _, page := range doc.Pages {
		pageObject, err := dictionary(objects[page.Object])
		if err != nil {
			return navigationPages{}, err
		}
		if pageObject["/Type"] != "/Page" {
			return fail("physical page object is missing or changed")
		}
		if pageObject["/Annots"] == nil {
			continue
		}
		value, err := resolve(pageObject["/Annots"])
		if err != nil {
			return navigationPages{}, err
		}
		annotations, ok := value.([]any)
		if !ok {
			return fail("page annotations are invalid")
		}
		for _, value := range annotations {
			annotation, err := dictionary(value)
			if err != nil {
				return navigationPages{}, err
			}
			if annotation["/Subtype"] != "/Link" {
				continue
			}
			if annotation["/Dest"] == nil {
				action, err := dictionary(annotation["/A"])
				if err != nil || action["/S"] != "/URI" {
					return fail("link action is missing or unsupported")
				}
				continue
			}
			if annotation["/A"] != nil {
				return fail("link destination and action conflict")
			}
			name, ok := annotation["/Dest"].(string)
			if !ok || !strings.HasPrefix(name, "/") || all[strings.TrimPrefix(name, "/")] == 0 {
				return fail("internal link has no resolved named destination")
			}
			linked[strings.TrimPrefix(name, "/")] = true
		}
	}
	out := navigationPages{Count: len(doc.Pages), Targets: map[string]int{}}
	for _, target := range nav.Targets {
		if target.ID == "" || all[target.ID] == 0 || !linked[target.ID] || out.Targets[target.ID] != 0 {
			return fail("required destination or internal link is missing or ambiguous")
		}
		out.Targets[target.ID] = all[target.ID]
	}
	if err := validateNavigationPages(nav, out); err != nil {
		return navigationPages{}, err
	}
	return out, nil
}
