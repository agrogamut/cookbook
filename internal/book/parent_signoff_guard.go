package book

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
)

type Book2SignoffExpectation struct {
	sourceHash string
	blocks     []bookdocx.Block
}

func (n NativeSet) Book2SignoffExpectation(book Book2) (*Book2SignoffExpectation, error) {
	want := nativeSignoff(book.Child, book.Metadata, book.SignoffCredits)
	blocks := n.Books[1].Modules["B2-56"].Blocks
	if len(blocks) < len(want) || n.fallback == nil {
		return nil, fmt.Errorf("Book 2 sign-off source is unavailable")
	}
	if len(want) != n.book2SignoffCount || len(want) > 0 && (n.book2SignoffLocalizedHash == "" || nativeObjectHash(blocks[len(blocks)-len(want):]) != n.book2SignoffLocalizedHash) {
		return nil, fmt.Errorf("Book 2 localized sign-off changed after localization")
	}
	start := len(blocks) - len(want)
	for _, cell := range nativeBlockCells(want, nativeModulePath(2, "B2-56")) {
		suffix := strings.TrimPrefix(cell.Path, nativeModulePath(2, "B2-56")+"/Blocks/")
		var index int
		if _, err := fmt.Sscanf(suffix, "%d/", &index); err != nil {
			return nil, fmt.Errorf("Book 2 sign-off source is unavailable")
		}
		rest := strings.SplitN(suffix, "/", 2)
		path := fmt.Sprintf("%s/Blocks/%d/%s", nativeModulePath(2, "B2-56"), start+index, rest[1])
		owner := n.fallback.Bindings[path].Owner
		if owner.Source != "assembled-form" || owner.Revision != nativeContentHash(want) || owner.EnglishSHA256 != nativeHash(*cell.Value) {
			return nil, fmt.Errorf("Book 2 sign-off source is unavailable")
		}
	}
	for i, credit := range book.SignoffCredits {
		heading, table := blocks[start+2+i*2], blocks[start+3+i*2]
		if heading.Role != "signoff-heading" || heading.Paragraph == nil || len(heading.Paragraph.Runs) == 0 || table.Role != "signoff-table" || table.Table == nil || !table.Table.Header || !table.Table.Writable || len(table.Table.Rows) != 2 || len(table.Table.Rows[0]) != 3 || len(table.Table.Rows[1]) != 3 || table.Table.Rows[1][0] != credit.Name || table.Table.Rows[1][1] != "" || table.Table.Rows[1][2] != "" {
			return nil, fmt.Errorf("Book 2 sign-off does not match the generation credits")
		}
	}
	for _, block := range blocks[:start] {
		if block.Role == "signoff-heading" || block.Role == "signoff-table" {
			return nil, fmt.Errorf("Book 2 sign-off does not match the generation credits")
		}
	}
	data, err := json.Marshal(blocks[start:])
	if err != nil {
		return nil, err
	}
	var copied []bookdocx.Block
	if err := json.Unmarshal(data, &copied); err != nil {
		return nil, err
	}
	return &Book2SignoffExpectation{sourceHash: nativeContentHash(want), blocks: copied}, nil
}

func validateParentBook2Signoff(doc bookdocx.ReaderDocument, options ReaderOptions) error {
	if doc.Book != 2 || options.Book2 == nil {
		return nil
	}
	book := options.Book2
	want := nativeSignoff(book.Child, book.Metadata, book.SignoffCredits)
	if options.Book2Signoff != nil {
		if options.Book2Signoff.sourceHash != nativeContentHash(want) {
			return fmt.Errorf("Book 2 sign-off does not match the generation credits")
		}
		want = options.Book2Signoff.blocks
	}
	found := 0
	for _, node := range doc.Nodes {
		if node.Module == nil || node.Module.Code != "B2-56" {
			continue
		}
		found++
		blocks := node.Module.Content.Blocks
		if len(blocks) < len(want) || !reflect.DeepEqual(blocks[len(blocks)-len(want):], want) && len(want) != 0 {
			return fmt.Errorf("Book 2 sign-off does not match the generation credits")
		}
		for _, block := range blocks[:len(blocks)-len(want)] {
			if block.Role == "signoff-heading" || block.Role == "signoff-table" {
				return fmt.Errorf("Book 2 sign-off does not match the generation credits")
			}
		}
	}
	if found == 0 && options.Book1SourceContract == Book1SourceLegacyUnbound {
		matches, roles := 0, 0
		for _, node := range doc.Nodes {
			if node.Module == nil {
				continue
			}
			blocks := node.Module.Content.Blocks
			for _, block := range blocks {
				if block.Role == "signoff-heading" || block.Role == "signoff-table" {
					roles++
				}
			}
			for i := 0; len(want) > 0 && i+len(want) <= len(blocks); i++ {
				if reflect.DeepEqual(blocks[i:i+len(want)], want) {
					matches++
				}
			}
		}
		if (len(want) == 0 && roles == 0) || (len(want) > 0 && matches == 1 && roles == len(want)-2) {
			return nil
		}
		return fmt.Errorf("Book 2 sign-off does not match the generation credits")
	}
	if found > 1 || found == 0 && len(want) != 0 {
		return fmt.Errorf("Book 2 sign-off does not match the generation credits")
	}
	return nil
}
