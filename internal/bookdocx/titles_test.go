package bookdocx

import (
	"testing"

	"github.com/madamgy/recipie/internal/bookmasters"
)

func TestModuleTitlesMatchPinnedMasterBindings(t *testing.T) {
	masters, err := bookmasters.Catalog()
	if err != nil {
		t.Fatal(err)
	}
	for _, master := range masters {
		titles, err := ModuleTitles(master.Book, master.Language, master.Version)
		if err != nil {
			t.Fatal(err)
		}
		bindings, err := Bindings(master.Book, master.Language, master.Version)
		if err != nil {
			t.Fatal(err)
		}
		if len(titles) != len(bindings.Bindings) {
			t.Fatalf("title count differs for %s", master.Path)
		}
		for _, binding := range bindings.Bindings {
			if hash([]byte(titles[binding.Code])) != binding.TitleSHA256 {
				t.Fatalf("title differs at %s/%s/table%d/row%d/cell2", master.Path, binding.Part, binding.Table, binding.Row)
			}
		}
	}
	titles, err := ModuleTitles(2, "en", "v1")
	if err != nil {
		t.Fatal(err)
	}
	for code, want := range map[string]string{"B2-01": "Cover and identity", "B2-03": "Contents and indexes", "B2-56": "Evidence and version"} {
		if titles[code] != want {
			t.Fatalf("exact source title %s: got %q", code, titles[code])
		}
	}
	if _, err := ModuleTitles(2, "en", "unknown"); err == nil {
		t.Fatal("unknown source version accepted")
	}
}
