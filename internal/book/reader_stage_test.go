package book

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/profile"
	"golang.org/x/net/html"
)

func TestReaderStageFullFixture(t *testing.T) {
	path := os.Getenv("BOOK_STAGE_FIXTURE")
	live := readerLiveRequested(t)
	if path == "" && !live {
		t.Skip("set BOOK_STAGE_FIXTURE to the retained assembled source fixture")
	}
	if path != "" && live {
		t.Fatal("choose one reader fixture source")
	}
	var fixture struct {
		Stored profile.Stored
		Set    Set
	}
	var data []byte
	var prepare func(*NativeSet)
	if live {
		stored, set, pool := readerLiveFixture(t)
		fixture.Stored, fixture.Set = stored, set
		prepare = func(n *NativeSet) { readerLiveBindings(t, pool, fixture.Set, n) }
	} else {
		var err error
		data, err = os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &fixture); err != nil {
			t.Fatal(err)
		}
	}
	before, _ := json.Marshal(fixture)
	beforeLive := readerLiveState(fixture.Stored, fixture.Set)
	bindings := NativeBindings(fixture.Stored, fixture.Set)
	if err := NativePhotos(&bindings, fixture.Set); err != nil {
		t.Fatal(err)
	}
	if prepare != nil {
		prepare(&bindings)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	defer ShutdownBrowser()
	pair := bindings.PairedReferenceExpectation()
	result, err := RenderReader(ctx, bindings.Books[0], ReaderOptions{Book1: &fixture.Set.Book1, Book2: &fixture.Set.Book2, ExpectedBook: 1, ExpectedLanguage: fixture.Set.Book1.Metadata.Language, ExpectedChildID: &fixture.Stored.ChildID, PairedReferences: &pair})
	if err != nil {
		t.Fatal(err)
	}
	dir := os.Getenv("BOOK_STAGE_OUTPUT")
	if live {
		dir = t.TempDir()
	}
	if dir != "" {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := readerFixtureWrite(live, filepath.Join(dir, "book1.pdf"), result.PDF); err != nil {
			t.Fatal(err)
		}
		if err := readerFixtureWrite(live, filepath.Join(dir, "book1.html"), result.HTML); err != nil {
			t.Fatal(err)
		}
	}
	found := false
	for i, page := range pageBoxes(t, result.PDF) {
		var words []string
		for _, word := range page.Words {
			if word.YMin < 800 {
				words = append(words, word.Text)
			}
		}
		text := strings.Join(words, " ")
		if strings.Contains(text, "Preschool: Preschool") {
			found = true
			if strings.HasSuffix(text, "Preschool: Preschool") {
				t.Errorf("stage heading orphaned on physical page %d", i+1)
			}
		}
	}
	if !found {
		t.Fatal("original stage label missing")
	}
	after, _ := json.Marshal(fixture)
	if !bytes.Equal(before, after) {
		t.Fatal("stage rendering changed the assembled source")
	}
	if live && beforeLive != readerLiveState(fixture.Stored, fixture.Set) {
		t.Fatal("stage rendering changed in-memory source context")
	}
	if live {
		t.Logf("STAGE_FIXTURE fresh in-process assembly PDF sha256=%x", sha256.Sum256(result.PDF))
	} else {
		t.Logf("STAGE_FIXTURE sha256=%x PDF sha256=%x", sha256.Sum256(data), sha256.Sum256(result.PDF))
	}
}

func stageLayoutBlocks(t *testing.T) []bookdocx.Block {
	t.Helper()
	s := Section{BlockID: "B1-007", Title: "Synthetic stage fixture", Stage: &StagePage{Current: &AgeStage{StageCode: "Preschool", StageName: "Preschool", DisplayAge: "36-59 months", MilkContext: "FIRST-STAGE-VALUE", ComplementaryFood: "FOOD-VALUE", TextureMinimum: "TEXTURE-VALUE", TextureProgression: "PROGRESSION-VALUE", SelfFeeding: "SELF-FEEDING-VALUE", ResponsiveFeeding: "RESPONSIVE-VALUE", QuantityRule: "QUANTITY-VALUE", HardExclusion: "SAFETY-VALUE", ReviewStatus: "SOURCE-STATUS"}}}
	blocks := nativeSection(s)
	for i, b := range blocks {
		if b.Paragraph != nil && readerRuns(*b.Paragraph) == "Preschool: Preschool" {
			return blocks[i : i+2]
		}
	}
	t.Fatal("native stage producer missing")
	return nil
}

func TestReaderStageNativeBoundaries(t *testing.T) {
	defer ShutdownBrowser()
	for _, language := range []string{"en", "bn", "hi"} {
		for _, control := range []struct {
			name      string
			preceding int
			repeat    int
			firstOnly bool
		}{
			{"start", 0, 0, false}, {"short210", 210, 0, false}, {"short225", 225, 0, false}, {"short240", 240, 0, false}, {"long-table", 225, 35, false}, {"overheight-row", 225, 400, true},
		} {
			t.Run(language+"/"+control.name, func(t *testing.T) {
				blocks := stageLayoutBlocks(t)
				for i := range blocks[1].Table.Rows {
					if control.repeat > 0 && (!control.firstOnly || i == 0) {
						blocks[1].Table.Rows[i][1] += " " + strings.Repeat(fmt.Sprintf("Stage%d detail. ", i), control.repeat)
					}
				}
				before, _ := json.Marshal(blocks)
				var body strings.Builder
				readerBlocks(&body, blocks, "B1-28", readerTestLocale(t, language))
				prefix := ""
				if control.preceding > 0 {
					prefix = fmt.Sprintf(`<div style="height:%dmm">PRECEDING</div>`, control.preceding)
				}
				pdf, pages := readerNativePDF(t, language, prefix+`<table class="reader-context"><tbody>`+body.String()+`</tbody></table>`)
				if dir := os.Getenv("BOOK_STAGE_OUTPUT"); dir != "" {
					if err := os.MkdirAll(dir, 0700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(dir, language+"-"+control.name+".pdf"), pdf, 0600); err != nil {
						t.Fatal(err)
					}
				}
				firstPage := -1
				for i, page := range pages {
					text := strings.Join(strings.Fields(page), " ")
					if strings.Contains(text, "FIRST-STAGE-VALUE") {
						firstPage = i
						if !strings.Contains(text, "Preschool: Preschool") {
							t.Fatalf("first stage row separated from heading: %q", text)
						}
					}
					if strings.Contains(text, "Preschool: Preschool") && !strings.Contains(text, "-VALUE") && !strings.Contains(text, "detail.") && !strings.Contains(text, "SOURCE-STATUS") {
						t.Fatal("stage heading has no table content")
					}
					if control.repeat > 0 && strings.Contains(text, "detail.") && !strings.Contains(text, "Preschool: Preschool") {
						t.Fatal("stage continuation lost its qualification")
					}
				}
				if firstPage < 0 {
					t.Fatal("first stage row absent")
				}
				all := strings.Join(strings.Fields(strings.Join(pages, " ")), " ")
				for i, row := range blocks[1].Table.Rows {
					marker := strings.Fields(row[1])[0]
					if strings.Count(all, marker) != 1 {
						t.Fatalf("source value %q lost or duplicated", marker)
					}
					if control.repeat > 0 && (!control.firstOnly || i == 0) && strings.Count(all, fmt.Sprintf("Stage%d", i)) != control.repeat {
						t.Fatal("long source marker lost or duplicated across repeated headers")
					}
				}
				wantDetails := control.repeat
				if !control.firstOnly {
					wantDetails *= len(blocks[1].Table.Rows)
				}
				if strings.Count(all, "detail.") != wantDetails {
					t.Fatal("long source words lost or duplicated across repeated headers")
				}
				for _, page := range pageBoxes(t, pdf) {
					for _, word := range page.Words {
						if word.XMin < 20*72/25.4-1 || word.XMax > 190*72/25.4+1 || word.YMin < 22*72/25.4-1 || word.YMax > 277*72/25.4+1 {
							t.Fatalf("stage text outside body margins: %+v", word)
						}
					}
				}
				after, _ := json.Marshal(blocks)
				if !bytes.Equal(before, after) {
					t.Fatal("stage presentation changed its source blocks")
				}
			})
		}
	}
}

func TestReaderStageSourceRows(t *testing.T) {
	for _, long := range []bool{false, true} {
		blocks := stageLayoutBlocks(t)
		if blocks[0].Role != "stage-heading" || blocks[1].Role != "stage-table" {
			t.Fatal("native stage producer lacks paired roles")
		}
		if long {
			blocks[1].Table.Rows[2][1] = strings.Repeat("Exact long field. ", 150)
		}
		before, _ := json.Marshal(blocks)
		var out strings.Builder
		readerBlocks(&out, blocks, "B1-28", readerTestLocale(t, "en"))
		tables := compactHTMLNodes(t, out.String(), func(n *html.Node) bool {
			return n.Data == "table" && compactClass(n, "reader-stage")
		})
		var got [][]string
		for _, table := range tables {
			var rendered strings.Builder
			if err := html.Render(&rendered, table); err != nil {
				t.Fatal(err)
			}
			headers := compactHTMLNodes(t, rendered.String(), func(n *html.Node) bool { return n.Data == "th" })
			if len(headers) == 0 || compactNodeText(headers[0]) != "Preschool: Preschool" {
				t.Fatal("stage qualification missing from semantic header")
			}
			for _, row := range compactRows(table) {
				if len(row) == 1 {
					if len(headers) != 2 {
						t.Fatal("long field lacks repeated row label")
					}
					row = []string{compactNodeText(headers[1]), row[0]}
				}
				got = append(got, row)
			}
		}
		want := make([][]string, len(blocks[1].Table.Rows))
		for i, row := range blocks[1].Table.Rows {
			want[i] = append([]string(nil), row...)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("stage rows changed: got %v, want %v", got, want)
		}
		after, _ := json.Marshal(blocks)
		if !bytes.Equal(before, after) {
			t.Fatal("stage renderer changed source blocks")
		}
	}
}
