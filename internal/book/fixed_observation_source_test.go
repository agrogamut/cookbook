package book

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/profile"
	"golang.org/x/net/html"
)

func TestObservationSourceOriginalWord(t *testing.T) {
	path := os.Getenv("BOOK_OBSERVATION_SOURCE_ARCHIVE")
	if path == "" {
		t.Skip("original supplied Word archive required")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != observationArchiveSHA {
		t.Fatal("archive identity changed")
	}
	member := growthLogZipMember(t, raw, "Book 1 Eng- FIXED content for all.docx")
	if fmt.Sprintf("%x", sha256.Sum256(member)) != observationWordSHA {
		t.Fatal("Word identity changed")
	}
	doc := growthLogZipMember(t, member, "word/document.xml")
	var parsed struct {
		Body struct {
			Elements []struct {
				XMLName xml.Name
				XML     string `xml:",innerxml"`
			} `xml:",any"`
		} `xml:"body"`
	}
	if err := xml.Unmarshal(doc, &parsed); err != nil {
		t.Fatal(err)
	}
	for _, e := range observationSource {
		actual := parsed.Body.Elements[e.D-1]
		if actual.XMLName.Local != e.Kind || growthLogXMLText(t, actual.XML) != e.Text {
			t.Fatalf("source D%d changed", e.D)
		}
		if e.Kind != "tbl" {
			continue
		}
		ordinal := 0
		for _, before := range parsed.Body.Elements[:e.D] {
			if before.XMLName.Local == "tbl" {
				ordinal++
			}
		}
		if ordinal != e.Table {
			t.Fatalf("wrong table identity D%d/T%d", e.D, e.Table)
		}
		var table struct {
			Rows []struct {
				Cells []struct {
					XML string `xml:",innerxml"`
				} `xml:"tc"`
			} `xml:"tr"`
		}
		if err := xml.Unmarshal([]byte("<tbl>"+actual.XML+"</tbl>"), &table); err != nil {
			t.Fatal(err)
		}
		var rows [][]string
		for _, row := range table.Rows {
			var cells []string
			for _, cell := range row.Cells {
				cells = append(cells, growthLogXMLText(t, cell.XML))
			}
			rows = append(rows, cells)
		}
		if !reflect.DeepEqual(rows, e.Rows) {
			t.Fatalf("table source D%d changed", e.D)
		}
	}
}

func observationFixture(t *testing.T, held bool) (bookdocx.Request, ReaderOptions, Set) {
	t.Helper()
	s, set := pairReferenceFixture(t)
	s.LinkedSwallowingConcern = held
	set.Book1.Sections = []Section{
		{BlockID: "B1-003", Title: "Recorded measurements", TemplateID: "B1-GROWTH-01", Growth: []GrowthRow{{MeasuredOn: "2026-01-02", WeightKg: "12.3", Interpretation: "Recorded note remains unchanged"}}},
		{BlockID: "B1-023", Title: "Toilet progress", TemplateID: "B1-DAILY-01", Prose: []string{"Independent toilet progress source"}},
		{BlockID: "B1-024", Title: "Medical review", TemplateID: "B1-DAILY-01", Prose: []string{"Independent medical review source"}},
	}
	set = heldSet(s, set)
	n := NativeBindings(s, set)
	paired := n.PairedReferenceExpectation()
	return n.Books[0], ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en", PairedReferences: &paired}, set
}

func TestObservationSourceOwnershipAndIdempotence(t *testing.T) {
	s, set := pairReferenceFixture(t)
	n := NativeBindings(s, set)
	before, _ := json.Marshal(n.Books)
	n.nativeObservationSource()
	after, _ := json.Marshal(n.Books)
	if !bytes.Equal(before, after) {
		t.Fatal("source binding absent or duplicated")
	}
	for _, code := range []string{"B1-09", "B1-39"} {
		owners := 0
		for path, binding := range n.fallback.Bindings {
			if strings.HasPrefix(path, nativeModulePath(1, code)+"/") && binding.Owner.Source == "supplied-word/"+code {
				owners++
				if binding.Owner.ArchiveSHA256 != observationArchiveSHA || binding.Owner.MemberSHA256 != observationWordSHA || !strings.Contains(binding.Owner.Field, observationSourcePrefix) || binding.Owner.EnglishSHA256 == "" {
					t.Fatal("source provenance incomplete")
				}
			}
		}
		if owners == 0 {
			t.Fatalf("source owner missing for%s", code)
		}
	}
}

func TestGrowthRecordProjectionAndOwnership(t *testing.T) {
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("held-%t", held), func(t *testing.T) {
			_, options, set := observationFixture(t, held)
			s, _ := pairReferenceFixture(t)
			s.LinkedSwallowingConcern = held
			n := NativeBindings(s, set)
			paired := n.PairedReferenceExpectation()
			options.PairedReferences = &paired
			raw, err := bookdocx.ReadContent(context.Background(), n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			prepared, err := PrepareParentReader(raw, options)
			if err != nil {
				t.Fatal(err)
			}
			sourceBlocks := nativeSection(set.Book1.Sections[0])
			sourceTableIndex := -1
			for i, block := range sourceBlocks {
				if block.Role == "writing-table" {
					sourceTableIndex = i
				}
			}
			if sourceTableIndex < 0 {
				t.Fatal("recorded measurement source table missing")
			}
			contentBlocks := append([]bookdocx.Block(nil), sourceBlocks...)
			contentTable := *sourceBlocks[sourceTableIndex].Table
			contentTable.Widths = nil
			contentBlocks[sourceTableIndex].Table = &contentTable
			expectedRevision := nativeContentHash(contentBlocks)
			for _, code := range []string{"B1-09", "B1-11", "B1-13"} {
				var rawTable, preparedTable *bookdocx.Table
				for _, node := range raw.Nodes {
					if node.Module != nil && node.Module.Code == code {
						for _, block := range node.Module.Content.Blocks {
							if block.Role == "writing-table" {
								rawTable = block.Table
							}
						}
					}
				}
				for _, node := range prepared.Nodes {
					if node.Module != nil && node.Module.Code == code {
						for _, block := range node.Module.Content.Blocks {
							if block.Role == "writing-table" {
								preparedTable = block.Table
							}
						}
					}
				}
				if rawTable == nil || !reflect.DeepEqual(rawTable, preparedTable) || !reflect.DeepEqual(rawTable.Widths, []int{16, 10, 11, 20, 13, 17, 13}) || len(rawTable.Rows) < 2 || rawTable.Rows[1][0] != "2026-01-02" || rawTable.Rows[1][1] != "12.3" || rawTable.Rows[1][5] != "Recorded note remains unchanged" {
					t.Fatalf("%s lost recorded values or presentation during preparation", code)
				}
				moduleTableIndex := -1
				for i, block := range n.Books[0].Modules[code].Blocks {
					if block.Role == "writing-table" {
						moduleTableIndex = i
					}
				}
				if moduleTableIndex < 0 {
					t.Fatalf("%s binding table missing", code)
				}
				checkOwners := func() error {
					for _, column := range []int{0, 1, 5} {
						path := fmt.Sprintf("%s/Blocks/%d/Table/Rows/1/%d", nativeModulePath(1, code), moduleTableIndex, column)
						binding, ok := n.fallback.Bindings[path]
						field := fmt.Sprintf("B1-003/%d/Table/Rows/1/%d", sourceTableIndex, column)
						if !ok || binding.Owner.Source != "provider-section/B1-003" || binding.Owner.Field != field || binding.Owner.Revision != expectedRevision || binding.Owner.EnglishSHA256 != nativeHash(rawTable.Rows[1][column]) {
							return fmt.Errorf("%s recorded column %d has incorrect source ownership", code, column)
						}
					}
					return nil
				}
				if err := checkOwners(); err != nil {
					t.Fatal(err)
				}
				notePath := fmt.Sprintf("%s/Blocks/%d/Table/Rows/1/5", nativeModulePath(1, code), moduleTableIndex)
				original := n.fallback.Bindings[notePath]
				wrong := original
				wrong.Owner.Source = "incorrect-owner"
				n.fallback.Bindings[notePath] = wrong
				if err := checkOwners(); err == nil {
					t.Fatalf("%s accepted the wrong recorded note owner", code)
				}
				n.fallback.Bindings[notePath] = original
			}
		})
	}
}

func TestObservationSourceWholeRemoval(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, codes := range [][]string{{"B1-09"}, {"B1-39"}, {"B1-09", "B1-39"}} {
			t.Run(fmt.Sprintf("held-%t/%s", held, strings.Join(codes, "+")), func(t *testing.T) {
				req, opts, _ := observationFixture(t, held)
				removeObservationSources(&req, codes...)
				doc, err := bookdocx.ReadContent(context.Background(), req)
				if err != nil {
					t.Fatal(err)
				}
				var out bytes.Buffer
				if err := RenderReaderHTML(&out, doc, opts); err == nil || out.Len() != 0 {
					t.Fatal("missing required source reached HTML")
				}
				result, err := RenderReader(context.Background(), req, opts)
				if err == nil || len(result.HTML) != 0 || len(result.PDF) != 0 || len(result.DOCX) != 0 {
					t.Fatal("missing required source reached PDF output")
				}
				opts.Book1SourceContract = Book1SourceLegacyUnbound
				if len(codes) == 2 {
					if err := validateObservationSource(doc, opts); err != nil {
						t.Fatalf("source-free legacy observation rejected: %v", err)
					}
					prepared, err := PrepareParentReader(doc, opts)
					if err != nil {
						t.Fatal(err)
					}
					if err := validatePreparedObservationSource(prepared, opts, false); err != nil {
						t.Fatalf("source-free prepared observation rejected: %v", err)
					}
				} else {
					if err := validateObservationSource(doc, opts); err == nil || !strings.Contains(err.Error(), "fixed observation source") {
						t.Fatalf("partial legacy observation claim accepted: %v", err)
					}
					out.Reset()
					err = RenderReaderHTML(&out, doc, opts)
					result, readerErr := RenderReader(context.Background(), req, opts)
					if err == nil || out.Len() != 0 || readerErr == nil || len(result.HTML) != 0 || len(result.PDF) != 0 || len(result.DOCX) != 0 {
						t.Fatalf("partial legacy source reached output: HTML %v, reader %v", err, readerErr)
					}
				}
			})
		}
	}
}

func removeObservationSources(req *bookdocx.Request, codes ...string) {
	for _, code := range codes {
		m := req.Modules[code]
		var kept []bookdocx.Block
		for _, b := range m.Blocks {
			if !strings.HasPrefix(b.Source, observationSourcePrefix) && !reflect.DeepEqual(b, nativeAbsentText("B1-09", observationReferenceGap)) {
				kept = append(kept, b)
			}
		}
		m.Blocks = kept
		req.Modules[code] = m
	}
}

func TestObservationSourceUnknownContract(t *testing.T) {
	req, opts, _ := observationFixture(t, false)
	opts.Book1SourceContract = Book1SourceContract(255)
	doc, err := bookdocx.ReadContent(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := RenderReaderHTML(&out, doc, opts); err == nil || out.Len() != 0 {
		t.Fatal("unknown contract reached HTML")
	}
	result, err := RenderReader(context.Background(), req, opts)
	if err == nil || len(result.HTML) != 0 || len(result.PDF) != 0 || len(result.DOCX) != 0 {
		t.Fatal("unknown contract reached PDF output")
	}
}

func TestObservationSourceIdentitySpoof(t *testing.T) {
	for _, spoof := range []string{"book", "language"} {
		t.Run(spoof, func(t *testing.T) {
			req, opts, _ := observationFixture(t, false)
			removeObservationSources(&req, "B1-09", "B1-39")
			doc, err := bookdocx.ReadContent(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			if spoof == "book" {
				doc.Book, req.Book = 2, 2
			} else {
				doc.Language, req.Language = "bn", "bn"
			}
			var out bytes.Buffer
			if err := RenderReaderHTML(&out, doc, opts); err == nil || out.Len() != 0 {
				t.Fatal("spoofed source identity reached HTML")
			}
			result, err := RenderReader(context.Background(), req, opts)
			if err == nil || len(result.HTML) != 0 || len(result.PDF) != 0 || len(result.DOCX) != 0 {
				t.Fatal("spoofed source identity reached PDF output")
			}
		})
	}
}

func TestObservationSourceRejectsExtraContent(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, code := range []string{"B1-09", "B1-39"} {
			for _, extra := range []string{"unsupported claim", "No dated stool, urine or toilet observations were recorded. Observation cells remain blank."} {
				t.Run(fmt.Sprintf("held-%t/%s/%s", held, code, extra), func(t *testing.T) {
					req, opts, _ := observationFixture(t, held)
					m := req.Modules[code]
					m.Blocks = append(m.Blocks, nativeText(extra))
					req.Modules[code] = m
					doc, err := bookdocx.ReadContent(context.Background(), req)
					if err != nil {
						t.Fatal(err)
					}
					var out bytes.Buffer
					if err := RenderReaderHTML(&out, doc, opts); err == nil || out.Len() != 0 {
						t.Fatal("extra content reached HTML")
					}
					result, err := RenderReader(context.Background(), req, opts)
					if err == nil || len(result.HTML) != 0 || len(result.PDF) != 0 || len(result.DOCX) != 0 {
						t.Fatal("extra content reached PDF output")
					}
				})
			}
		}
	}
}

func TestObservationSourceRejectsDuplicateDestination(t *testing.T) {
	for _, code := range []string{"B1-09", "B1-39"} {
		req, opts, _ := observationFixture(t, false)
		doc, err := bookdocx.ReadContent(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		doc.Nodes = append(doc.Nodes, bookdocx.ReaderNode{Module: &bookdocx.ReaderModule{Code: code, Content: bookdocx.Module{Blocks: []bookdocx.Block{nativeText("unsupported claim")}}}})
		var out bytes.Buffer
		if err := RenderReaderHTML(&out, doc, opts); err == nil || out.Len() != 0 {
			t.Fatalf("duplicate destination %s reached output", code)
		}
	}
}

func TestObservationSourceRejectsTitleTampering(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, code := range []string{"B1-09", "B1-39"} {
			for _, mutation := range []string{"text", "empty-paragraph", "empty-run", "style", "bold", "italic", "source-slot"} {
				t.Run(fmt.Sprintf("held-%t/%s/%s", held, code, mutation), func(t *testing.T) {
					req, opts, _ := observationFixture(t, held)
					doc, err := bookdocx.ReadContent(context.Background(), req)
					if err != nil {
						t.Fatal(err)
					}
					prepared, err := PrepareParentReader(doc, opts)
					if err != nil {
						t.Fatal(err)
					}
					alter := func(d *bookdocx.ReaderDocument) {
						for _, node := range d.Nodes {
							if node.Module == nil || node.Module.Code != code {
								continue
							}
							title := &node.Module.Title
							switch mutation {
							case "text":
								(*title)[0].Runs[0].Text = "Altered title"
							case "empty-paragraph":
								*title = append(*title, bookdocx.ReaderParagraph{})
							case "empty-run":
								(*title)[0].Runs = append((*title)[0].Runs, bookdocx.Run{})
							case "style":
								(*title)[0].Style = "Heading1"
							case "bold":
								(*title)[0].Runs[0].Bold = true
							case "italic":
								(*title)[0].Runs[0].Italic = true
							case "source-slot":
								(*title)[0].SourceSlot = "untrusted/title"
							}
							return
						}
						t.Fatalf("destination %s missing", code)
					}
					alter(&doc)
					var out bytes.Buffer
					if err := RenderReaderHTML(&out, doc, opts); err == nil || out.Len() != 0 {
						t.Fatalf("held %t tampered title for %s reached output", held, code)
					}
					alter(&prepared)
					if _, err := PreparedObservationSource(prepared, opts); err == nil {
						t.Fatalf("held %t tampered prepared title for %s accepted", held, code)
					}
					out.Reset()
					if err := RenderReaderHTML(&out, prepared, opts); err == nil || out.Len() != 0 {
						t.Fatalf("held %t tampered prepared title for %s reached output", held, code)
					}
				})
			}
		}
	}
}

func TestObservationSourcePreparedProjection(t *testing.T) {
	for _, held := range []bool{false, true} {
		req, opts, _ := observationFixture(t, held)
		doc, err := bookdocx.ReadContent(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		prepared, err := PrepareParentReader(doc, opts)
		if err != nil {
			t.Fatal(err)
		}
		audit, err := PreparedObservationSource(prepared, opts)
		if err != nil {
			t.Fatalf("held %t trusted prepared projection rejected: %v", held, err)
		}
		if audit.WordSHA != observationWordSHA || audit.AssetSHA == "" || !reflect.DeepEqual(audit.Expected, []string{"B1-09", "B1-39"}) || !reflect.DeepEqual(audit.Effective, audit.Expected) || audit.Held != held || !reflect.DeepEqual(audit.Gaps, []string{observationReferenceGap, observationInputGap}) {
			t.Fatal("prepared source audit lost provenance or gap")
		}
		encoded, err := json.Marshal(prepared)
		if err != nil {
			t.Fatal(err)
		}
		for _, mutation := range []string{"extra", "duplicate", "removed", "forged-gap", "title"} {
			var changed bookdocx.ReaderDocument
			if err := json.Unmarshal(encoded, &changed); err != nil {
				t.Fatal(err)
			}
			copyTestOmissionAuthority(t, prepared, changed)
			for i := range changed.Nodes {
				m := changed.Nodes[i].Module
				if m == nil || m.Code != "B1-39" {
					continue
				}
				switch mutation {
				case "extra":
					m.Content.Blocks = append(m.Content.Blocks, nativeText("unsupported claim"))
				case "duplicate":
					changed.Nodes = append(changed.Nodes, bookdocx.ReaderNode{Module: &bookdocx.ReaderModule{Code: "B1-39"}})
				case "removed":
					changed.Nodes[i].Module = nil
				case "forged-gap":
					m.Content.Blocks = []bookdocx.Block{nativeText("unsupported gap")}
				case "title":
					m.Title = []bookdocx.ReaderParagraph{{Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "Altered title"}}}}}
				}
				break
			}
			if _, err := PreparedObservationSource(changed, opts); err == nil {
				t.Fatalf("held %t prepared mutation %s accepted", held, mutation)
			}
		}
	}
}

func TestObservationSourceLegacyLanguageContract(t *testing.T) {
	_, _, set := observationFixture(t, false)
	for _, language := range []string{"bn", "hi"} {
		b := set.Book1
		b.Metadata.Language = language
		var out bytes.Buffer
		if err := RenderHTML(&out, Kind1, b.Metadata, b); err == nil || out.Len() != 0 {
			t.Fatalf("current legacy renderer accepted unavailable %s source", language)
		}
		out.Reset()
		if err := RenderHTMLWithBook1SourceContract(&out, Kind1, b.Metadata, b, Book1SourceLegacyUnbound); err != nil || out.Len() == 0 {
			t.Fatalf("explicit old-only %s renderer rejected: %v", language, err)
		}
	}
}

func TestObservationSourceLegacyAuditClaimedSource(t *testing.T) {
	req, opts, _ := observationFixture(t, false)
	doc, err := bookdocx.ReadContent(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := PrepareParentReader(doc, opts)
	if err != nil {
		t.Fatal(err)
	}
	opts.Book1SourceContract = Book1SourceLegacyUnbound
	if _, err := PreparedObservationSource(prepared, opts); err != nil {
		t.Fatalf("valid legacy source rejected: %v", err)
	}
	encoded, err := json.Marshal(prepared)
	if err != nil {
		t.Fatal(err)
	}
	for _, mutation := range []string{"altered", "partial", "duplicate", "unbound"} {
		t.Run(mutation, func(t *testing.T) {
			var changed bookdocx.ReaderDocument
			if err := json.Unmarshal(encoded, &changed); err != nil {
				t.Fatal(err)
			}
			copyTestOmissionAuthority(t, prepared, changed)
			for _, node := range changed.Nodes {
				m := node.Module
				if m == nil || (m.Code != "B1-09" && m.Code != "B1-39") {
					continue
				}
				if mutation == "unbound" {
					var kept []bookdocx.Block
					for _, b := range m.Content.Blocks {
						if !strings.HasPrefix(b.Source, observationSourcePrefix) {
							kept = append(kept, b)
						}
					}
					m.Content.Blocks = kept
					continue
				}
				if m.Code != "B1-39" {
					continue
				}
				for i, b := range m.Content.Blocks {
					if b.Source != observationSourcePrefix+"D875/T47" {
						continue
					}
					switch mutation {
					case "altered":
						b.Table.Rows[0][1] = "changed"
					case "partial":
						m.Content.Blocks = append(m.Content.Blocks[:i], m.Content.Blocks[i+1:]...)
					case "duplicate":
						changed.Nodes = append(changed.Nodes, bookdocx.ReaderNode{Module: &bookdocx.ReaderModule{Code: "B1-39"}})
					}
					break
				}
				break
			}
			_, err := PreparedObservationSource(changed, opts)
			if mutation == "unbound" && err != nil {
				t.Fatalf("explicit source-free older document rejected: %v", err)
			}
			if mutation != "unbound" && err == nil {
				t.Fatal("invalid claimed legacy source accepted")
			}
		})
	}
}

func TestObservationSourceLegacyClaimedProjection(t *testing.T) {
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("held-%t", held), func(t *testing.T) {
			req, opts, _ := observationFixture(t, held)
			opts.Book1SourceContract = Book1SourceLegacyUnbound
			doc, err := bookdocx.ReadContent(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			if err := validateObservationSource(doc, opts); err != nil {
				t.Fatalf("valid claimed raw: %v", err)
			}
			prepared, err := PrepareParentReader(doc, opts)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := PreparedObservationSource(prepared, opts); err != nil {
				t.Fatalf("valid claimed prepared: %v", err)
			}
			for _, mutation := range []string{"extra", "forged-gap", "one-module-removed", "wrong-source", "missing-book", "missing-identity", "wrong-identity"} {
				t.Run(mutation, func(t *testing.T) {
					bad, badOpts, _ := observationFixture(t, held)
					badOpts.Book1SourceContract = Book1SourceLegacyUnbound
					m := bad.Modules["B1-39"]
					switch mutation {
					case "extra":
						m.Blocks = append(m.Blocks, nativeText("unsupported claim"))
					case "forged-gap":
						m.Blocks = append([]bookdocx.Block{nativeText("unverified gap")}, m.Blocks...)
					case "wrong-source":
						for i := range m.Blocks {
							if strings.HasPrefix(m.Blocks[i].Source, observationSourcePrefix) {
								m.Blocks[i].Source = "supplied-word/observation/unknown"
								break
							}
						}
					case "missing-book":
						badOpts.Book1 = nil
					case "missing-identity":
						badOpts.ExpectedBook, badOpts.ExpectedLanguage = 0, ""
					case "wrong-identity":
						badOpts.ExpectedBook = 2
					}
					bad.Modules["B1-39"] = m
					if mutation == "one-module-removed" {
						removeObservationSources(&bad, "B1-39")
					}
					content, err := bookdocx.ReadContent(context.Background(), bad)
					if err != nil {
						t.Fatal(err)
					}
					var out bytes.Buffer
					if err := RenderReaderHTML(&out, content, badOpts); err == nil || out.Len() != 0 {
						t.Fatal("invalid legacy claim reached HTML")
					}
					result, err := RenderReader(context.Background(), bad, badOpts)
					if err == nil || len(result.HTML) != 0 || len(result.PDF) != 0 || len(result.DOCX) != 0 {
						t.Fatal("invalid legacy claim reached output")
					}
				})
			}
			for _, mutation := range []string{"extra", "title-style", "title-empty-run"} {
				var changed bookdocx.ReaderDocument
				data, err := json.Marshal(prepared)
				if err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(data, &changed); err != nil {
					t.Fatal(err)
				}
				copyTestOmissionAuthority(t, prepared, changed)
				for _, node := range changed.Nodes {
					if node.Module == nil || node.Module.Code != "B1-39" {
						continue
					}
					switch mutation {
					case "extra":
						node.Module.Content.Blocks = append(node.Module.Content.Blocks, nativeText("unsupported claim"))
					case "title-style":
						node.Module.Title[0].Style = "Heading1"
					case "title-empty-run":
						node.Module.Title[0].Runs = append(node.Module.Title[0].Runs, bookdocx.Run{})
					}
				}
				if _, err := PreparedObservationSource(changed, opts); err == nil {
					t.Fatalf("prepared legacy claim accepted %s", mutation)
				}
				var out bytes.Buffer
				if err := RenderReaderHTML(&out, changed, opts); err == nil || out.Len() != 0 {
					t.Fatalf("prepared legacy claim reached HTML: %s", mutation)
				}
			}
			removeObservationSources(&req, "B1-09", "B1-39")
			old, err := bookdocx.ReadContent(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			oldOpts := opts
			oldOpts.ExpectedBook, oldOpts.ExpectedLanguage = 0, ""
			if err := validateObservationSource(old, oldOpts); err != nil {
				t.Fatalf("source-free old raw: %v", err)
			}
			oldPrepared, err := PrepareParentReader(old, oldOpts)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := PreparedObservationSource(oldPrepared, oldOpts); err != nil {
				t.Fatalf("source-free old prepared: %v", err)
			}
		})
	}
}

func TestObservationSourceLegacyMisplacedClaim(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, placement := range []string{"entry", "unrelated-module", "source-slot"} {
			t.Run(fmt.Sprintf("held-%t/%s", held, placement), func(t *testing.T) {
				req, opts, _ := observationFixture(t, held)
				opts.Book1SourceContract = Book1SourceLegacyUnbound
				doc, err := bookdocx.ReadContent(context.Background(), req)
				if err != nil {
					t.Fatal(err)
				}
				prepared, err := PrepareParentReader(doc, opts)
				if err != nil {
					t.Fatal(err)
				}
				claim := nativeText("misplaced claim")
				claim.Source = observationSourcePrefix + "D874"
				mutate := func(d *bookdocx.ReaderDocument) {
					if placement == "source-slot" {
						d.Nodes = append(d.Nodes, bookdocx.ReaderNode{Paragraph: &bookdocx.ReaderParagraph{SourceSlot: claim.Source}})
						return
					}
					code := "B1-39"
					if placement == "unrelated-module" {
						code = "B1-08"
					}
					for _, node := range d.Nodes {
						if node.Module == nil || node.Module.Code != code {
							continue
						}
						if placement == "entry" {
							node.Module.Content.Entries = append(node.Module.Content.Entries, bookdocx.Entry{ID: "misplaced", Blocks: []bookdocx.Block{claim}})
						} else {
							node.Module.Content.Blocks = append(node.Module.Content.Blocks, claim)
						}
						return
					}
					t.Fatal("test destination missing")
				}
				mutate(&doc)
				mutate(&prepared)
				var out bytes.Buffer
				if err := RenderReaderHTML(&out, doc, opts); err == nil || out.Len() != 0 {
					t.Fatal("misplaced raw claim reached HTML")
				}
				if _, err := PreparedObservationSource(prepared, opts); err == nil {
					t.Fatal("misplaced prepared claim accepted")
				}
				out.Reset()
				if err := RenderReaderHTML(&out, prepared, opts); err == nil || out.Len() != 0 {
					t.Fatal("misplaced prepared claim reached HTML")
				}
				if placement != "source-slot" {
					code := "B1-39"
					if placement == "unrelated-module" {
						code = "B1-08"
					}
					m := req.Modules[code]
					if placement == "entry" {
						m.Entries = append(m.Entries, bookdocx.Entry{ID: "misplaced", Blocks: []bookdocx.Block{claim}})
					} else {
						m.Blocks = append(m.Blocks, claim)
					}
					req.Modules[code] = m
					result, err := RenderReader(context.Background(), req, opts)
					if err == nil || len(result.HTML) != 0 || len(result.PDF) != 0 || len(result.DOCX) != 0 {
						t.Fatal("misplaced request claim reached output")
					}
				}
			})
		}
	}
}

func TestObservationSourceLegacyPreparedClaimRemoval(t *testing.T) {
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("held-%t", held), func(t *testing.T) {
			req, opts, _ := observationFixture(t, held)
			opts.Book1SourceContract = Book1SourceLegacyUnbound
			raw, err := bookdocx.ReadContent(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			prepared, err := PrepareParentReader(raw, opts)
			if err != nil {
				t.Fatal(err)
			}
			if audit, err := PreparedObservationSourceFromRaw(raw, prepared, opts); err != nil || audit.Phase != "raw-and-prepared" {
				t.Fatalf("valid bound phase audit: %+v, %v", audit, err)
			}
			byteFree := raw
			byteFree.DOCX = nil
			if audit, err := PreparedObservationSourceFromRaw(byteFree, prepared, opts); err != nil || audit.Phase != "raw-and-prepared" {
				t.Fatalf("byte-free raw phase audit: %+v, %v", audit, err)
			}
			for _, node := range prepared.Nodes {
				if node.Module == nil || (node.Module.Code != "B1-09" && node.Module.Code != "B1-39") {
					continue
				}
				var kept []bookdocx.Block
				for _, b := range node.Module.Content.Blocks {
					if !strings.HasPrefix(b.Source, observationSourcePrefix) && !reflect.DeepEqual(b, nativeAbsentText("B1-09", observationReferenceGap)) {
						kept = append(kept, b)
					}
				}
				node.Module.Content.Blocks = kept
			}
			if err := validatePreparedObservationSource(prepared, opts, observationSourceClaimed(raw)); err == nil {
				t.Fatal("raw claim vanished during preparation")
			}
			if _, err := PreparedObservationSourceFromRaw(raw, prepared, opts); err == nil {
				t.Fatal("phase-bound audit accepted removed sources")
			}
			if _, err := prepareObservationReader(raw, opts, func(bookdocx.ReaderDocument, ReaderOptions) (bookdocx.ReaderDocument, error) {
				return prepared, nil
			}); err == nil {
				t.Fatal("shared reader preparation accepted a removed raw claim")
			}
			wrongBook := prepared
			wrongBook.Book = 2
			if _, err := prepareObservationReader(raw, opts, func(bookdocx.ReaderDocument, ReaderOptions) (bookdocx.ReaderDocument, error) {
				return wrongBook, nil
			}); err == nil {
				t.Fatal("shared reader preparation accepted removed source with changed book")
			}
			standalone, err := PreparedObservationSource(prepared, opts)
			if err != nil || standalone.Phase != "prepared-only" {
				t.Fatalf("standalone audit misstates its phase: %+v, %v", standalone, err)
			}
			removeObservationSources(&req, "B1-09", "B1-39")
			old, err := bookdocx.ReadContent(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			oldPrepared, err := PrepareParentReader(old, opts)
			if err != nil {
				t.Fatal(err)
			}
			if audit, err := PreparedObservationSourceFromRaw(old, oldPrepared, opts); err != nil || audit.Phase != "raw-and-prepared" {
				t.Fatalf("source-free older phase audit: %+v, %v", audit, err)
			}
		})
	}
}

func TestObservationSourceLegacyOldBook2(t *testing.T) {
	s, set := pairReferenceFixture(t)
	req := NativeBindings(s, set).Books[1]
	doc, err := bookdocx.ReadContent(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	opts := ReaderOptions{Book1SourceContract: Book1SourceLegacyUnbound}
	if err := validatePreparedObservationSource(doc, opts, false); err != nil {
		t.Fatalf("source-free old Book 2: %v", err)
	}
	doc.Nodes = append(doc.Nodes, bookdocx.ReaderNode{Paragraph: &bookdocx.ReaderParagraph{SourceSlot: observationSourcePrefix + "D874"}})
	if err := validatePreparedObservationSource(doc, opts, false); err == nil {
		t.Fatal("misplaced claim accepted in Book 2")
	}
}

func TestObservationSourceAssembledFixture(t *testing.T) {
	path := os.Getenv("BOOK_OBSERVATION_ASSEMBLED_FIXTURE")
	if path == "" {
		t.Skip("private assembled fixture required")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, held := range []bool{false, true} {
		var fixture struct {
			Stored profile.Stored
			Set    Set
		}
		if err := json.Unmarshal(data, &fixture); err != nil {
			t.Fatal(err)
		}
		if len(fixture.Set.Book1.Sections) == 0 || fixture.Set.Book1.Metadata.Language != "en" {
			t.Fatal("complete English assembled fixture required")
		}
		if held {
			fixture.Stored.LinkedSwallowingConcern = true
			fixture.Set = heldSet(fixture.Stored, fixture.Set)
		}
		bindings := NativeBindings(fixture.Stored, fixture.Set)
		opts := ReaderOptions{Book1: &fixture.Set.Book1, Book2: &fixture.Set.Book2, ExpectedBook: 1, ExpectedLanguage: "en"}
		doc, err := bookdocx.ReadContent(context.Background(), bindings.Books[0])
		if err != nil {
			t.Fatal(err)
		}
		if err := validateObservationSource(doc, opts); err != nil {
			t.Fatalf("held %t assembled raw projection: %v", held, err)
		}
		prepared, err := PrepareParentReader(doc, opts)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := PreparedObservationSource(prepared, opts); err != nil {
			t.Fatalf("held %t assembled prepared projection: %v", held, err)
		}
	}
	t.Logf("assembled fixture sha256=%x", sha256.Sum256(data))
}

func TestObservationSourceFreshAssembly(t *testing.T) {
	if os.Getenv("BOOK_OBSERVATION_ASSEMBLED_DB") != "1" {
		t.Skip("admitted isolated database required")
	}
	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Fatal("admitted isolated database URL required")
	}
	pool := testPool(t)
	asOf := time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)
	for _, held := range []bool{false, true} {
		s := storedProfileAged(36)
		s.DateOfBirth = asOf.AddDate(-3, 0, 0)
		s.LanguageID = "en"
		s.LinkedSwallowingConcern = held
		b, _, err := AssembleBook1(context.Background(), pool, s, asOf)
		if err != nil || len(b.Sections) == 0 {
			t.Fatalf("held %t Book 1 assembly: %v", held, err)
		}
		set := heldSet(s, Set{AsOf: asOf, Book1: b, Book2: Book2{Metadata: Metadata{Language: "en"}}})
		n := NativeBindings(s, set)
		opts := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en"}
		doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
		if err != nil {
			t.Fatal(err)
		}
		if err := validateObservationSource(doc, opts); err != nil {
			t.Fatalf("held %t fresh raw assembly: %v", held, err)
		}
		prepared, err := PrepareParentReader(doc, opts)
		if err != nil {
			t.Fatal(err)
		}
		audit, err := PreparedObservationSource(prepared, opts)
		if err != nil || audit.Held != held {
			t.Fatalf("held %t fresh prepared assembly: %v", held, err)
		}
		inputJSON, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		rawJSON, err := json.Marshal(doc.Nodes)
		if err != nil {
			t.Fatal(err)
		}
		preparedJSON, err := json.Marshal(prepared.Nodes)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("held=%t as_of=%s input_sha256=%x raw_sha256=%x prepared_sha256=%x master=%s word=%s asset=%s", held, asOf.Format("2006-01-02"), sha256.Sum256(inputJSON), sha256.Sum256(rawJSON), sha256.Sum256(preparedJSON), doc.TemplateSHA256, audit.WordSHA, audit.AssetSHA)
	}
}

func TestObservationSourceLegacyRejectsInjectedSections(t *testing.T) {
	_, _, set := observationFixture(t, false)
	projected := parentLegacyObservationSources(set.Book1).(Book1)
	for _, variant := range []string{"duplicate", "altered", "unknown", "language"} {
		t.Run(variant, func(t *testing.T) {
			b := projected
			b.Sections = append([]Section(nil), projected.Sections...)
			switch variant {
			case "duplicate":
				b.Sections = append(b.Sections, b.Sections[0])
			case "altered":
				b.Sections[0].Title = "Changed source"
			case "unknown":
				b.Sections[0].BlockID = "B1-99"
			case "language":
				b.Metadata.Language = "bn"
			}
			var out bytes.Buffer
			if err := RenderHTML(&out, Kind1, b.Metadata, b); err == nil || out.Len() != 0 {
				t.Fatal("injected legacy source reached output")
			}
		})
	}
}

func TestObservationSourcePublicLegacyContract(t *testing.T) {
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("held-%t", held), func(t *testing.T) {
			_, _, set := observationFixture(t, held)
			before, err := json.Marshal(set.Book1)
			if err != nil {
				t.Fatal(err)
			}
			var old bytes.Buffer
			if err := RenderHTMLWithBook1SourceContract(&old, Kind1, set.Book1.Metadata, set.Book1, Book1SourceLegacyUnbound); err != nil {
				t.Fatalf("source-free older book: %v", err)
			}
			bodies := compactHTMLNodes(t, old.String(), func(n *html.Node) bool { return n.Type == html.ElementNode && n.Data == "body" })
			if len(bodies) != 1 || len(compactHTMLNodes(t, old.String(), func(n *html.Node) bool {
				return n.Type == html.ElementNode && n.Data == "table" && compactClass(n, "observation-methods")
			})) != 0 {
				t.Fatal("source-free older book acquired observation forms")
			}
			var current bytes.Buffer
			if err := RenderHTML(&current, Kind1, set.Book1.Metadata, set.Book1); err != nil {
				t.Fatalf("current book: %v", err)
			}
			checkObservationHTML(t, current.String())
			claimed := parentLegacyObservationSources(set.Book1).(Book1)
			var valid bytes.Buffer
			if err := RenderHTMLWithBook1SourceContract(&valid, Kind1, claimed.Metadata, claimed, Book1SourceLegacyUnbound); err != nil {
				t.Fatalf("valid claimed source: %v", err)
			}
			checkObservationHTML(t, valid.String())
			after, err := json.Marshal(set.Book1)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatal("public rendering changed the original model")
			}
			for _, variant := range []string{"changed", "partial", "duplicate"} {
				t.Run(variant, func(t *testing.T) {
					bad := claimed
					bad.Sections = append([]Section(nil), claimed.Sections...)
					index := -1
					for i, section := range bad.Sections {
						if section.TemplateID == "B1-OBSERVATION-SOURCE-01" {
							index = i
							break
						}
					}
					if index < 0 {
						t.Fatal("fixture has no claimed observation source")
					}
					switch variant {
					case "changed":
						bad.Sections[index].Title = "Changed"
					case "partial":
						bad.Sections[index].Title = ""
					case "duplicate":
						bad.Sections = append(bad.Sections, bad.Sections[index])
					}
					var out bytes.Buffer
					if err := RenderHTMLWithBook1SourceContract(&out, Kind1, bad.Metadata, bad, Book1SourceLegacyUnbound); err == nil || out.Len() != 0 {
						t.Fatalf("invalid claimed source produced %d bytes, err=%v", out.Len(), err)
					}
				})
			}
			for _, language := range []string{"bn", "hi"} {
				b := set.Book1
				b.Metadata.Language = language
				var out bytes.Buffer
				if err := RenderHTML(&out, Kind1, b.Metadata, b); err == nil || out.Len() != 0 {
					t.Fatalf("untranslated %s source produced %d bytes, err=%v", language, out.Len(), err)
				}
			}
		})
	}
}

func TestObservationSourceNativeLegacy(t *testing.T) {
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprint(held), func(t *testing.T) {
			req, opts, set := observationFixture(t, held)
			before, _ := json.Marshal(set)
			doc, err := bookdocx.ReadContent(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			docBefore, _ := json.Marshal(doc)
			var native, legacy bytes.Buffer
			if err := RenderReaderHTML(&native, doc, opts); err != nil {
				t.Fatal(err)
			}
			if err := RenderHTML(&legacy, Kind1, set.Book1.Metadata, set.Book1); err != nil {
				t.Fatal(err)
			}
			for renderer, output := range map[string]string{"native": native.String(), "legacy": legacy.String()} {
				t.Run(renderer, func(t *testing.T) { checkObservationHTML(t, output) })
			}
			if held && (len(set.Book2.MealSections) != 0 || len(set.RecipeReferences) != 0) {
				t.Fatal("hold changed")
			}
			after, _ := json.Marshal(set)
			docAfter, _ := json.Marshal(doc)
			if !bytes.Equal(before, after) || !bytes.Equal(docBefore, docAfter) {
				t.Fatal("source model changed")
			}
			projected := parentLegacyObservationSources(set.Book1).(Book1)
			var ids []string
			for _, sec := range projected.Sections {
				ids = append(ids, sec.BlockID)
				if sec.BlockID == "B1-023" && !reflect.DeepEqual(sec, set.Book1.Sections[1]) || sec.BlockID == "B1-024" && !reflect.DeepEqual(sec, set.Book1.Sections[2]) {
					t.Fatal("independent source section changed")
				}
			}
			if strings.Join(ids, ",") != "B1-09,B1-003,B1-023,B1-39,B1-024" {
				t.Fatalf("wrong source order: %v", ids)
			}
			if !reflect.DeepEqual(projected, parentLegacyObservationSources(projected)) {
				t.Fatal("legacy source duplicated")
			}
		})
	}
}

func checkObservationHTML(t *testing.T, output string) {
	t.Helper()
	bodies := compactHTMLNodes(t, output, func(n *html.Node) bool { return n.Type == html.ElementNode && n.Data == "body" })
	if len(bodies) != 1 {
		t.Fatal("rendered page body missing")
	}
	root := bodies[0]
	text := compactNodeText(root)
	var purposes []*html.Node
	_ = navigationWalk(root, func(node *html.Node) error {
		if navigationAttr(node, "data-navigation-purpose") != "" {
			purposes = append(purposes, node)
		}
		return nil
	})
	for _, purpose := range purposes {
		purpose.Parent.RemoveChild(purpose)
	}
	sourceText := compactNodeText(root)
	for _, e := range observationSource {
		if e.D == 188 || e.Text == "" || e.Kind == "tbl" {
			continue
		}
		if e.D >= 196 && e.D <= 200 {
			if strings.Contains(text, e.Text) {
				t.Fatalf("unreleased D%d printed", e.D)
			}
		} else if strings.Count(sourceText, e.Text) != 1 {
			t.Errorf("D%d must appear once in the source body, got%d", e.D, strings.Count(sourceText, e.Text))
		}
	}
	if strings.Contains(text, observationReferenceGap) {
		t.Fatal("absent reference placeholder printed")
	}
	for _, forbidden := range []string{"6.4–11.7", "18.2 (boys)", "3rd–97th percentile envelope", "B1-09", "B1-39"} {
		if strings.Contains(text, forbidden) {
			t.Errorf("unreleased or internal text %q", forbidden)
		}
	}
	methods := compactHTMLNodes(t, output, func(n *html.Node) bool { return n.Data == "table" && compactClass(n, "observation-methods") })
	if len(methods) != 1 {
		t.Fatal("measurement source table missing or duplicated")
	}
	for _, e := range observationSource {
		if e.Table == 8 {
			if !reflect.DeepEqual(compactRows(methods[0]), e.Rows[1:]) {
				t.Fatal("measurement source rows or columns changed")
			}
			for _, row := range e.Rows {
				for _, cell := range row {
					if !strings.Contains(text, cell) {
						t.Errorf("method source cell missing %q", cell)
					}
				}
			}
		}
		if e.Table != 47 && e.Table != 48 {
			continue
		}
		matches := 0
		var visit func(*html.Node)
		visit = func(n *html.Node) {
			var head *html.Node
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				if c.Data == "thead" {
					head = c
				}
			}
			if n.Type == html.ElementNode && n.Data == "table" && head != nil && strings.Contains(compactNodeText(head), e.Rows[0][1]) {
				var body *html.Node
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					if c.Data == "tbody" {
						body = c
					}
				}
				if body != nil {
					rows := 0
					for r := body.FirstChild; r != nil; r = r.NextSibling {
						if r.Data != "tr" {
							continue
						}
						rows++
						cells := 0
						for c := r.FirstChild; c != nil; c = c.NextSibling {
							if c.Data == "td" {
								cells++
								if compactNodeText(c) != "" {
									t.Fatal("source writing cell filled")
								}
							}
						}
						if cells != 6 {
							t.Fatalf("form has%d columns", cells)
						}
					}
					if rows != 3 {
						t.Fatalf("form has%d blank rows", rows)
					}
					matches++
				}
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				visit(c)
			}
		}
		visit(root)
		if matches != 1 {
			t.Fatalf("source T%d form count%d", e.Table, matches)
		}
	}
}

func TestObservationSourceRejectsDrift(t *testing.T) {
	for _, change := range []string{"text", "blank", "table", "identity", "module", "language", "duplicate", "gap"} {
		t.Run(change, func(t *testing.T) {
			req, opts, _ := observationFixture(t, false)
			doc, err := bookdocx.ReadContent(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			for _, node := range doc.Nodes {
				m := node.Module
				if m == nil || m.Code != "B1-39" {
					continue
				}
				for i, b := range m.Content.Blocks {
					if b.Source != observationSourcePrefix+"D875/T47" {
						continue
					}
					switch change {
					case "text":
						b.Table.Rows[0][1] = "Changed"
					case "blank":
						b.Table.Rows[1][0] = "Observation invented"
					case "table":
						b.Table.Rows = b.Table.Rows[:3]
					case "identity":
						m.Content.Blocks[i].Source = "wrong-source"
					case "module":
						m.Code = "B1-41"
					case "language":
						doc.Language = "bn"
					case "duplicate":
						m.Content.Blocks = append(m.Content.Blocks, observationBlocks("B1-39")...)
					case "gap":
						m.Content.Gap = "unavailable"
					}
					break
				}
			}
			var out bytes.Buffer
			if err := RenderReaderHTML(&out, doc, opts); err == nil || out.Len() != 0 {
				t.Fatal("source drift reached output")
			}
		})
	}
}

func TestObservationSourceLanguageAndMissingDestination(t *testing.T) {
	s, set := pairReferenceFixture(t)
	for _, language := range []string{"bn", "hi"} {
		set.Book1.Metadata.Language, s.LanguageID = language, language
		n := NativeBindings(s, set)
		if !strings.Contains(strings.Join(n.Omissions[0], " "), "no translated source") {
			t.Fatal("missing source gate")
		}
		doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
		if err != nil {
			t.Fatal(err)
		}
		opts := ReaderOptions{Book1: &set.Book1, ExpectedBook: 1, ExpectedLanguage: language}
		var out bytes.Buffer
		if err := RenderReaderHTML(&out, doc, opts); err == nil || out.Len() != 0 {
			t.Fatal("unsupported source language reached HTML")
		}
		result, err := RenderReader(context.Background(), n.Books[0], opts)
		if err == nil || len(result.HTML) != 0 || len(result.PDF) != 0 || len(result.DOCX) != 0 {
			t.Fatal("unsupported source language reached PDF output")
		}
		opts.Book1SourceContract = Book1SourceLegacyUnbound
		if err := validateObservationSource(doc, opts); err != nil {
			t.Fatalf("explicit legacy source language rejected: %v", err)
		}
		for _, code := range []string{"B1-09", "B1-39"} {
			for _, b := range n.Books[0].Modules[code].Blocks {
				if strings.HasPrefix(b.Source, observationSourcePrefix) {
					t.Fatal("source language extrapolated")
				}
			}
		}
		if !reflect.DeepEqual(parentLegacyObservationSources(set.Book1), set.Book1) {
			t.Fatal("legacy language extrapolated")
		}
	}
	n := NativeSet{Books: [2]bookdocx.Request{{Book: 1, Language: "en", Modules: map[string]bookdocx.Module{}}, {Book: 2}}}
	n.nativeObservationSource()
	if len(n.Omissions[0]) != 2 || len(n.Books[0].Modules) != 0 {
		t.Fatal("missing destination invented")
	}
}
