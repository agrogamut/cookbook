package book

import (
	"encoding/json"
	"testing"
)

func navigationJSONFixture() (map[string]any, map[string]any, navigationDocument) {
	objects := map[string]any{
		"trailer":   map[string]any{"value": map[string]any{"/Root": "1 0 R"}},
		"obj:1 0 R": map[string]any{"value": map[string]any{"/Type": "/Catalog", "/Dests": "4 0 R"}},
		"obj:2 0 R": map[string]any{"value": map[string]any{"/Type": "/Page", "/Annots": []any{"5 0 R"}}},
		"obj:3 0 R": map[string]any{"value": map[string]any{"/Type": "/Page"}},
		"obj:4 0 R": map[string]any{"value": map[string]any{"/target": []any{"3 0 R", "/XYZ", 57, 700, 0}}},
		"obj:5 0 R": map[string]any{"value": map[string]any{"/Subtype": "/Link", "/Dest": "/target"}},
	}
	doc := map[string]any{
		"version": 2,
		"pages": []any{
			map[string]any{"object": "2 0 R", "pageposfrom1": 1},
			map[string]any{"object": "3 0 R", "pageposfrom1": 2},
		},
		"qpdf": []any{map[string]any{"jsonversion": 2}, objects},
	}
	return doc, objects, navigationDocument{Book: 1, Targets: []navigationTarget{{ID: "target"}}}
}

func TestNavigationPDFMeasuresPhysicalDestination(t *testing.T) {
	doc, _, nav := navigationJSONFixture()
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	pages, err := navigationPagesFromJSON(data, nav)
	if err != nil || pages.Count != 2 || pages.Targets["target"] != 2 {
		t.Fatalf("wrong physical page: %+v %v", pages, err)
	}
}

func TestNavigationPDFRejectsMissingOrChangedDestinations(t *testing.T) {
	for _, change := range []string{"catalog", "destination", "unlinked", "unresolved", "cycle", "coordinates", "page-order", "duplicate-page", "version", "remote", "action"} {
		t.Run(change, func(t *testing.T) {
			doc, objects, nav := navigationJSONFixture()
			value := func(key string) map[string]any { return objects[key].(map[string]any)["value"].(map[string]any) }
			switch change {
			case "catalog":
				delete(value("obj:1 0 R"), "/Dests")
			case "destination":
				delete(value("obj:4 0 R"), "/target")
			case "unlinked":
				delete(value("obj:2 0 R"), "/Annots")
			case "unresolved":
				value("obj:5 0 R")["/Dest"] = "/other-target"
			case "cycle":
				objects["obj:4 0 R"] = map[string]any{"value": "4 0 R"}
			case "coordinates":
				value("obj:4 0 R")["/target"] = []any{"3 0 R", "/XYZ", "changed", 700, 0}
			case "page-order":
				doc["pages"].([]any)[1].(map[string]any)["pageposfrom1"] = 1
			case "duplicate-page":
				doc["pages"].([]any)[1].(map[string]any)["object"] = "2 0 R"
			case "version":
				doc["version"] = 1
			case "remote":
				delete(value("obj:5 0 R"), "/Dest")
				value("obj:5 0 R")["/A"] = map[string]any{"/S": "/GoToR", "/F": "u:book2.pdf", "/D": "/target"}
			case "action":
				value("obj:5 0 R")["/A"] = map[string]any{"/S": "/GoTo", "/D": "/other-target"}
			}
			data, err := json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			pages, err := navigationPagesFromJSON(data, nav)
			if err == nil || pages.Count != 0 || len(pages.Targets) != 0 {
				t.Fatalf("accepted %s damage: %+v %v", change, pages, err)
			}
		})
	}
}

func TestNavigationPDFOutputBoundCannotUsePromotedCopy(t *testing.T) {
	b := navigationLimitedBuffer{limit: 4}
	if _, err := b.Write([]byte("1234")); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Write([]byte("5")); err == nil || b.data.Len() != 4 {
		t.Fatal("measurement output exceeded its byte budget")
	}
}
