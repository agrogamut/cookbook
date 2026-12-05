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
	"github.com/madamgy/recipie/internal/profile"
)

const feedingCueWordSHA = "16789628be1499545abb6a1ee0b86277e8e979c55c3dc63f3f58d12db192968a"
const feedingCueSourcePrefix = "supplied-word/MC-014/" + feedingCueWordSHA + "/word/document.xml/"
const feedingCueArchiveSHA = "f2e2ce235ba67d6825ee97b69f4fcd8d78810bc80a65c95be7577b6ebae67487"
const feedingCueAssetSHA = "40acd13256b3ce932c1c95b3d5c88aa3dabcebe7342ba5d628390080ec6b50fc"

//go:embed assets/feeding-cue-guidance.json
var feedingCueSourceData []byte

type feedingCueParagraph struct {
	D     int
	Text  string
	Style string `json:"paragraph_style"`
	List  bool   `json:"list_item"`
	Runs  []bookdocx.Run
}

var feedingCueSource = func() struct {
	ArchiveSHA string `json:"archive_sha256"`
	MemberSHA  string `json:"member_sha256"`
	Blocks     []feedingCueParagraph
} {
	var source struct {
		ArchiveSHA string `json:"archive_sha256"`
		MemberSHA  string `json:"member_sha256"`
		Blocks     []feedingCueParagraph
	}
	if fmt.Sprintf("%x", sha256.Sum256(feedingCueSourceData)) != feedingCueAssetSHA {
		panic("feeding-cue source identity mismatch")
	}
	if err := json.Unmarshal(feedingCueSourceData, &source); err != nil || source.MemberSHA != feedingCueWordSHA || source.ArchiveSHA != feedingCueArchiveSHA || len(source.Blocks) != 22 {
		panic("feeding-cue source structure mismatch")
	}
	return source
}()

func feedingCueSourceBlocks() []bookdocx.Block {
	var blocks []bookdocx.Block
	for _, p := range feedingCueSource.Blocks {
		if p.D == 278 {
			continue
		}
		block := bookdocx.Block{Source: feedingCueSourcePrefix + "D" + strconv.Itoa(p.D), Paragraph: &bookdocx.Paragraph{Runs: append([]bookdocx.Run(nil), p.Runs...)}}
		if p.D == 277 {
			block.Paragraph.Runs = []bookdocx.Run{{Text: strings.TrimPrefix(p.Text, "MC-014 \u2014 "), Bold: true}}
		}
		if p.D == 296 {
			block.Role = "warning-heading"
		}
		if p.D == 297 {
			block.Role = "warning-body"
		}
		blocks = append(blocks, block)
	}
	return blocks
}

func (n *NativeSet) nativeFeedingCueGuidance(s profile.Stored, set Set) {
	cp, _, err := s.ToChildProfile(set.AsOf)
	if err != nil || !cp.HasFeedingCueConcern() {
		return
	}
	if n.Books[0].Language != "en" {
		n.Omissions[0] = append(n.Omissions[0], "MC-014: exact supplied feeding-cue guidance is available only in English; no translated source is bound.")
		return
	}
	m, ok := n.Books[0].Modules["B1-28"]
	if !ok {
		n.Omissions[0] = append(n.Omissions[0], "MC-014: responsive feeding destination B1-28 is missing.")
		return
	}
	blocks := feedingCueSourceBlocks()
	for _, b := range m.Blocks {
		if b.Source == blocks[0].Source {
			return
		}
	}
	if m.Gap != "" {
		n.Omissions[0] = append(n.Omissions[0], "B1-28: "+m.Gap)
		m.Blocks = append(m.Blocks, nativeGapBlock("B1-28", m.Gap))
		m.Gap = ""
	}
	for _, b := range blocks {
		n.nativeOwnBlocks(nativeModulePath(1, "B1-28"), []bookdocx.Block{b}, len(m.Blocks), nativeFallbackOwner{Source: "supplied-word/MC-014", Revision: feedingCueWordSHA, ArchiveSHA256: feedingCueArchiveSHA, MemberSHA256: feedingCueWordSHA, Field: b.Source}, true)
		m.Blocks = append(m.Blocks, b)
	}
	n.Books[0].Modules["B1-28"] = m
}

func feedingCueParts(m bookdocx.Module) (source, provider []bookdocx.Block) {
	for _, b := range m.Blocks {
		if strings.HasPrefix(b.Source, feedingCueSourcePrefix) {
			source = append(source, b)
		} else {
			provider = append(provider, b)
		}
	}
	return
}

func validateFeedingCueSource(d bookdocx.ReaderDocument) error {
	seen := false
	for _, node := range d.Nodes {
		if node.Module == nil {
			continue
		}
		m := node.Module
		for _, b := range m.Content.Blocks {
			if m.Code == "B1-28" && b.Source != "" && !strings.HasPrefix(b.Source, feedingCueSourcePrefix) && !strings.HasPrefix(b.Source, responsiveWordSHA+"/") && !strings.HasPrefix(b.Source, responsiveDriveSHA+"/") {
				return fmt.Errorf("feeding-cue source identity is unknown")
			}
		}
		source, _ := feedingCueParts(m.Content)
		if len(source) == 0 {
			continue
		}
		if seen || m.Code != "B1-28" || d.Book != 1 || d.Language != "en" || m.Content.Gap != "" || len(m.Content.Entries) != 0 || !reflect.DeepEqual(source, feedingCueSourceBlocks()) {
			return fmt.Errorf("feeding-cue guidance differs from its exact English Book 1 source binding")
		}
		seen = true
	}
	return nil
}
