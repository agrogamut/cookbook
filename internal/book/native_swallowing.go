package book

import (
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
)

const swallowingWordSHA = "16789628be1499545abb6a1ee0b86277e8e979c55c3dc63f3f58d12db192968a"
const swallowingArchiveSHA = "f2e2ce235ba67d6825ee97b69f4fcd8d78810bc80a65c95be7577b6ebae67487"
const swallowingSourceSHA = "df979fc8a0f7ae470e5ddf9097ad34fdd2542570d1ac4c7ad0f605a875c650ef"

//go:embed assets/swallowing-guidance.json
var swallowingSourceData []byte

type swallowingSourceParagraph struct {
	D     int
	Text  string
	Style string `json:"paragraph_style"`
	List  bool   `json:"list_item"`
	Runs  []bookdocx.Run
}

type swallowingSourceDocument struct {
	ArchiveSHA string  `json:"archive_sha256"`
	Member     string  `json:"member"`
	MemberSHA  string  `json:"member_sha256"`
	Part       string  `json:"part"`
	SourceCode string  `json:"source_code"`
	AgeRange   *[2]int `json:"source_age_range"`
	Status     string  `json:"source_status"`
	Blocks     []swallowingSourceParagraph
}

var swallowingSource = func() swallowingSourceDocument {
	var source swallowingSourceDocument
	if fmt.Sprintf("%x", sha256.Sum256(swallowingSourceData)) != swallowingSourceSHA {
		panic("swallowing guidance source identity mismatch")
	}
	if err := json.Unmarshal(swallowingSourceData, &source); err != nil || source.MemberSHA != swallowingWordSHA || source.ArchiveSHA != swallowingArchiveSHA || len(source.Blocks) != 25 {
		panic("swallowing guidance source structure mismatch")
	}
	return source
}()

func swallowingSourceBlocks() []bookdocx.Block {
	var blocks []bookdocx.Block
	for _, source := range swallowingSource.Blocks {
		if source.D == 252 {
			continue
		}
		block := bookdocx.Block{
			Source:    swallowingWordSHA + "/word/document.xml/D" + strconv.Itoa(source.D),
			Paragraph: &bookdocx.Paragraph{Runs: append([]bookdocx.Run(nil), source.Runs...)},
		}
		if source.D == 251 {
			block.Paragraph.Runs = []bookdocx.Run{{Text: strings.TrimPrefix(source.Text, "MC-013 \u2014 "), Bold: true}}
		}
		if source.D == 273 {
			block.Role = "warning-heading"
		}
		if source.D == 274 {
			block.Role = "warning-body"
		}
		blocks = append(blocks, block)
	}
	return blocks
}

func (n *NativeSet) nativeSwallowingGuidance(retainedConcern bool) {
	if !retainedConcern {
		return
	}
	if n.Books[0].Language != "en" {
		n.Omissions[0] = append(n.Omissions[0], "MC-013: exact supplied swallowing guidance is available only in English; no translated source is bound.")
		return
	}
	module, ok := n.Books[0].Modules["B1-08"]
	if !ok {
		n.Omissions[0] = append(n.Omissions[0], "MC-013: feeding and swallowing destination B1-08 is missing.")
		return
	}
	for _, b := range module.Blocks {
		if strings.HasPrefix(b.Source, swallowingWordSHA+"/") {
			return
		}
	}
	if module.Gap != "" {
		n.Omissions[0] = append(n.Omissions[0], "B1-08: "+module.Gap)
		module.Blocks = append(module.Blocks, nativeGapBlock("B1-08", module.Gap))
		module.Gap = ""
	}
	blocks := swallowingSourceBlocks()
	for i, block := range blocks {
		n.nativeOwnBlocks(nativeModulePath(1, "B1-08"), []bookdocx.Block{block}, len(module.Blocks)+i,
			nativeFallbackOwner{Source: "supplied-word/MC-013", Revision: swallowingWordSHA, ArchiveSHA256: swallowingArchiveSHA, MemberSHA256: swallowingWordSHA, Field: block.Source}, true)
	}
	module.Blocks = append(module.Blocks, blocks...)
	n.Books[0].Modules["B1-08"] = module
}

func swallowingParts(module bookdocx.Module) (source, provider []bookdocx.Block) {
	for _, b := range module.Blocks {
		if strings.HasPrefix(b.Source, swallowingWordSHA+"/") {
			source = append(source, b)
		} else {
			provider = append(provider, b)
		}
	}
	return
}

func validateSwallowingSource(document bookdocx.ReaderDocument) error {
	seen := false
	for _, node := range document.Nodes {
		if node.Module == nil {
			continue
		}
		module := node.Module
		for _, b := range module.Content.Blocks {
			if module.Code == "B1-08" && b.Source != "" && !strings.HasPrefix(b.Source, swallowingWordSHA+"/") {
				return fmt.Errorf("swallowing guidance source identity is unknown")
			}
		}
		source, _ := swallowingParts(module.Content)
		if len(source) == 0 {
			continue
		}
		if seen || document.Book != 1 || document.Language != "en" || module.Code != "B1-08" || module.Content.Gap != "" || len(module.Content.Entries) != 0 {
			return fmt.Errorf("swallowing guidance requires its single English Book 1 binding")
		}
		if !reflect.DeepEqual(source, swallowingSourceBlocks()) {
			return fmt.Errorf("swallowing guidance text or provenance differs from supplied source")
		}
		seen = true
	}
	return nil
}
