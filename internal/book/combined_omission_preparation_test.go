package book

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/aidraft"
	"github.com/madamgy/recipie/internal/bookdocx"
)

func combinedOmissionDocument() bookdocx.ReaderDocument {
	blocks := nativeGapBlocks("B1-19", absentScopeParagraphs["B1-19"][0].Source)
	blocks = append(blocks, nativeText("Synthetic selected meal category"))
	return bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 1, Language: "en"}, Nodes: []bookdocx.ReaderNode{
		{Module: &bookdocx.ReaderModule{Code: "B1-19", Content: bookdocx.Module{Blocks: blocks}}},
	}}
}

func combinedCopyDocument(t *testing.T, original bookdocx.ReaderDocument, trusted bool) bookdocx.ReaderDocument {
	t.Helper()
	data, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}
	var copy bookdocx.ReaderDocument
	if err := json.Unmarshal(data, &copy); err != nil {
		t.Fatal(err)
	}
	if trusted {
		for i, node := range original.Nodes {
			if node.Module != nil {
				if err := bookdocx.CopyModuleDisplayOmissions(node.Module.Code, node.Module.Content, copy.Nodes[i].Module.Content); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	return copy
}

func TestCombinedOmissionProofRejectsBeforeBrowser(t *testing.T) {
	for _, document := range []string{"raw", "prepared"} {
		for _, change := range []string{"json_roundtrip", "moved_pair", "lost_notice", "lost_scope", "wrong_owner", "edited_notice", "edited_scope"} {
			t.Run(document+"/"+change, func(t *testing.T) {
				_, set := pairReferenceFixture(t)
				expected := PairedReferenceExpectation{State: "available", References: []bookdocx.RecipeReference{set.RecipeReferences[0].Pointer}}
				raw, prepared := combinedOmissionDocument(), combinedOmissionDocument()
				result, err := sealReaderPreparation(ReaderResult{
					Result: bookdocx.Result{Document: raw.Document}, RawDocument: &raw, PreparedDocument: &prepared,
					HTML: []byte("<p>Source projection fixture</p>"), LayoutVersion: ReaderLayoutVersion,
				}, ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedChildID: &set.ChildID, PairedReferences: &expected})
				if err != nil {
					t.Fatal(err)
				}
				if err := validateReaderPreparation(result, set, expected); err != nil {
					t.Fatalf("unchanged preparation: %v", err)
				}
				target := result.RawDocument
				if document == "prepared" {
					target = result.PreparedDocument
				}
				before, _ := json.Marshal(target)
				module := target.Nodes[0].Module
				switch change {
				case "json_roundtrip":
					*target = combinedCopyDocument(t, *target, false)
				case "moved_pair":
					blocks := module.Content.Blocks
					module.Content.Blocks = []bookdocx.Block{blocks[2], blocks[0], blocks[1]}
				case "lost_notice", "lost_scope":
					index := 0
					if change == "lost_scope" {
						index = 1
					}
					module.Content.Blocks[index] = combinedCopyDocument(t, *target, false).Nodes[0].Module.Content.Blocks[index]
				case "wrong_owner":
					module.Code = "B1-18"
				case "edited_notice":
					module.Content.Blocks[0].Paragraph.Runs[0].Text += " changed"
				case "edited_scope":
					module.Content.Blocks[1].Paragraph.Runs[0].Text += " changed"
				}
				if change == "json_roundtrip" || strings.HasPrefix(change, "lost_") {
					after, _ := json.Marshal(target)
					if !bytes.Equal(before, after) {
						t.Fatal("private-proof control changed public bytes")
					}
				}
				out, omissions, err := FinalizeReaderPair(context.Background(), set, [2]ReaderResult{result, result}, expected, aidraft.Disabled)
				if err == nil || !strings.Contains(err.Error(), "preparation") || !reflect.DeepEqual(out, [2]ReaderResult{}) || len(omissions) != 0 {
					t.Fatalf("changed proof escaped preparation before printing: %v", err)
				}
				t.Logf("rejected at preparation: %v", err)
			})
		}
	}
}

func TestCombinedOmissionProofTrustedCopy(t *testing.T) {
	_, set := pairReferenceFixture(t)
	expected := PairedReferenceExpectation{State: "available", References: []bookdocx.RecipeReference{set.RecipeReferences[0].Pointer}}
	raw, prepared := combinedOmissionDocument(), combinedOmissionDocument()
	result, err := sealReaderPreparation(ReaderResult{RawDocument: &raw, PreparedDocument: &prepared}, ReaderOptions{
		Book1: &set.Book1, Book2: &set.Book2, ExpectedChildID: &set.ChildID, PairedReferences: &expected,
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, prepared = combinedCopyDocument(t, raw, true), combinedCopyDocument(t, prepared, true)
	if err := validateReaderPreparation(result, set, expected); err != nil {
		t.Fatalf("trusted exact copy lost authority: %v", err)
	}
}

func TestCombinedRecipeProofRejectsBeforeBrowser(t *testing.T) {
	for _, document := range []string{"raw", "prepared"} {
		for _, change := range []string{"lost", "module", "entry", "source"} {
			t.Run(document+"/"+change, func(t *testing.T) {
				_, set := pairReferenceFixture(t)
				expected := PairedReferenceExpectation{State: "available", References: []bookdocx.RecipeReference{set.RecipeReferences[0].Pointer}}
				owner := bookdocx.NoticeOwner{Module: "B2-09", EntryID: "synthetic-recipe", SourceKey: "synthetic-source"}
				const reason = "Cooked yield and household measures are not recorded."
				raw := bookdocx.ReaderDocument{Nodes: []bookdocx.ReaderNode{{Module: &bookdocx.ReaderModule{Code: owner.Module, Content: bookdocx.Module{Entries: []bookdocx.Entry{{
					ID: owner.EntryID, SourceKey: owner.SourceKey, Blocks: nativeNoticeBlocks(owner, "", reason),
				}}}}}}}
				prepared := combinedCopyDocument(t, raw, true)
				result, err := sealReaderPreparation(ReaderResult{RawDocument: &raw, PreparedDocument: &prepared}, ReaderOptions{
					Book1: &set.Book1, Book2: &set.Book2, ExpectedChildID: &set.ChildID, PairedReferences: &expected,
				})
				if err != nil {
					t.Fatal(err)
				}
				if err := validateReaderPreparation(result, set, expected); err != nil {
					t.Fatal(err)
				}
				target := result.RawDocument
				if document == "prepared" {
					target = result.PreparedDocument
				}
				before, _ := json.Marshal(target)
				switch change {
				case "lost":
					*target = combinedCopyDocument(t, *target, false)
				case "module":
					owner.Module = "B2-10"
				case "entry":
					owner.EntryID += "-other"
				case "source":
					owner.SourceKey += "-other"
				}
				if change != "lost" {
					target.Nodes[0].Module.Content.Entries[0].Blocks = nativeNoticeBlocks(owner, "", reason)
				}
				after, _ := json.Marshal(target)
				if !bytes.Equal(before, after) {
					t.Fatal("entry proof control changed public bytes")
				}
				out, omissions, err := FinalizeReaderPair(context.Background(), set, [2]ReaderResult{result, result}, expected, aidraft.Disabled)
				if err == nil || !strings.Contains(err.Error(), "preparation") || !reflect.DeepEqual(out, [2]ReaderResult{}) || len(omissions) != 0 {
					t.Fatalf("entry proof escaped preparation before printing: %v", err)
				}
				t.Logf("rejected entry proof at preparation: %v", err)
			})
		}
	}
}
