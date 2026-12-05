package bookdocx

import "testing"

func TestMasterContentsSourceSlots(t *testing.T) {
	for _, language := range []string{"en", "bn", "hi"} {
		for _, book := range []int{1, 2} {
			parts, err := MasterContents(book, language, "v1")
			if err != nil {
				t.Fatal(err)
			}
			bindings, err := Bindings(book, language, "v1")
			if err != nil {
				t.Fatal(err)
			}
			seenSlots, seenModules := map[string]bool{}, map[string]bool{}
			for _, part := range parts {
				if part.RowSlot == "" || part.HeadingSlot == "" || part.Title == "" || part.Purpose == "" || seenSlots[part.HeadingSlot] || len(part.Modules) == 0 {
					t.Fatalf("invalid source part: %+v", part)
				}
				seenSlots[part.HeadingSlot] = true
				for _, code := range part.Modules {
					if seenModules[code] {
						t.Fatalf("module belongs to multiple contents parts: %s", code)
					}
					seenModules[code] = true
				}
			}
			if len(seenModules) != len(bindings.Bindings) {
				t.Fatal("contents did not account for every bound module")
			}
		}
	}
}

func TestMasterContentsRejectsUnknownSource(t *testing.T) {
	for _, args := range []struct {
		book              int
		language, version string
	}{{3, "en", "v1"}, {1, "xx", "v1"}, {1, "en", "v2"}} {
		if _, err := MasterContents(args.book, args.language, args.version); err == nil {
			t.Fatal("unknown source accepted")
		}
	}
}
