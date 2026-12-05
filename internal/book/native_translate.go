package book

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/madamgy/recipie/internal/aidraft"
	"github.com/madamgy/recipie/internal/bookdocx"
)

// Protect coded identities and numeric facts, never a word merely because it has a hyphen.
var nativeProtected = regexp.MustCompile(`https?://\S+|` +
	`(?:[A-Za-z]:[\\/]|[\\/])?(?:[A-Za-z0-9_.-]+[\\/])*[A-Za-z0-9][A-Za-z0-9_.-]*\.(?i:xlsx|docx|zip|pdf)\b|` +
	`\b[A-Za-z][A-Za-z0-9]*(?:_[A-Za-z0-9]+)+\b|` +
	`\b(?:ALG|MG|IAP|WHO|GENERIC)-[A-Z0-9_-]+\b|_{2,}|` +
	`\b[[:xdigit:]]{64}\b|\b[[:xdigit:]]{8}(?:-[[:xdigit:]]{4}){3}-[[:xdigit:]]{12}\b|` +
	`\b[A-Z][A-Z_-]*[0-9][A-Z0-9_-]*\b|\b[Bb]ook[12]\b|\b[vV][0-9]+(?:\.[0-9]+)*\b|` +
	`\b[0-9]{4}-[0-9]{2}-[0-9]{2}\b|` +
	`[-+]?(?:[0-9]+(?:\.[0-9]+)?|\.[0-9]+)(?:[ \t]*(?:(?:g|kg|mg|µg|μg|mcg|cm|mm|mL|ml|L|kcal|kJ|min|h|mo|IU)\b|%))?`)
var nativeMarker = regexp.MustCompile(`ZXQ[0-9]+QXZ`)

// LocalizeNative translates only inserted content; the six fixed masters never enter this path.
func LocalizeNative(ctx context.Context, n *NativeSet, drafter aidraft.Drafter) error {
	catalog, err := loadNativeFallback()
	if err != nil {
		return err
	}
	return localizeNativeWithCatalog(ctx, n, drafter, catalog)
}

func localizeNativeWithCatalog(ctx context.Context, n *NativeSet, drafter aidraft.Drafter, catalog *nativeFallbackCatalog) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := n.verifyInternalReferences(); err != nil {
		return err
	}
	for _, request := range n.Books {
		for code, module := range request.Modules {
			if err := module.ValidateDisplayOmissions(code); err != nil {
				return err
			}
		}
	}
	if n.book2SignoffCount > 0 {
		blocks := n.Books[1].Modules["B2-56"].Blocks
		if len(blocks) < n.book2SignoffCount || nativeObjectHash(blocks[len(blocks)-n.book2SignoffCount:]) != n.book2SignoffOriginalHash {
			return fmt.Errorf("Book 2 sign-off source changed before localization")
		}
	}
	work := *n
	encoded, err := json.Marshal(n.Books)
	if err != nil {
		return err
	}
	work.Books = [2]bookdocx.Request{}
	if err := json.Unmarshal(encoded, &work.Books); err != nil {
		return err
	}
	for bi, request := range n.Books {
		for code, original := range request.Modules {
			if err := bookdocx.CopyModuleDisplayOmissions(code, original, work.Books[bi].Modules[code]); err != nil {
				return err
			}
		}
	}
	for i := range work.Omissions {
		work.Omissions[i] = append([]string(nil), n.Omissions[i]...)
	}
	for bi := range work.Books {
		req := &work.Books[bi]
		target, translate := targetLanguageName[req.Language]
		if !translate {
			continue
		}
		protected := nativeProtectedFor(&work, req.Language)
		keys := make([]string, 0, len(req.Modules))
		for key := range req.Modules {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		values := make([]bookdocx.Module, len(keys))
		var cells []nativeCell
		for i, key := range keys {
			values[i] = req.Modules[key]
			m := &values[i]
			if req.Language == "bn" {
				nativeSourceIndexTitles(m.Blocks, &work)
			}
			prefix := nativeModulePath(bi+1, key)
			if m.Gap != "" {
				cells = append(cells, nativeCell{prefix + "/Gap", &m.Gap})
			}
			cells = append(cells, nativeBlockCells(m.Blocks, prefix)...)
			for j := range m.Entries {
				cells = append(cells, nativeBlockCells(m.Entries[j].Blocks, fmt.Sprintf("%s/Entries/%d", prefix, j))...)
			}
		}
		var masked []string
		var tokens [][]string
		type pendingCell struct {
			value *string
			index int
		}
		var pending []pendingCell
		unique := map[string]int{}
		for _, cell := range cells {
			if err := ctx.Err(); err != nil {
				return err
			}
			if bi == 1 {
				internal, err := work.checkInternalReference(cell)
				if err != nil {
					return err
				}
				if internal {
					continue
				}
			}
			text := *cell.Value
			var binding nativeFallbackBinding
			if work.fallback != nil {
				binding = work.fallback.Bindings[cell.Path]
			}
			if identity := binding.Identity; identity != nil && identity.Passthrough {
				if identity.Start != 0 || identity.End != len(text) || text != identity.Value {
					return fmt.Errorf("book%d identity field mismatch", bi+1)
				}
				continue
			}
			if strings.TrimSpace(text) == "" || nativeVerbatim(text) {
				continue
			}
			if protected != nativeProtected && strings.IndexFunc(protected.ReplaceAllString(text, ""), unicode.IsLetter) < 0 {
				continue
			}
			input, values, slots, err := nativeProtect(text, protected, binding.Identity)
			if err != nil {
				return fmt.Errorf("book%d protected input: %w", bi+1, err)
			}
			output, hit, err := catalog.lookup(ctx, req.Language, input, slots, binding.Owner)
			if err != nil {
				return err
			}
			if hit {
				restored, err := nativeRestore(output, values)
				if err != nil {
					return fmt.Errorf("book%d catalog response: %w", bi+1, err)
				}
				*cell.Value = restored
				continue
			}
			// Ownership was checked for this occurrence before sharing a live request.
			key := input + "\x00" + nativeObjectHash(values)
			index, ok := unique[key]
			if !ok {
				index = len(masked)
				unique[key] = index
				masked = append(masked, input)
				tokens = append(tokens, values)
			}
			pending = append(pending, pendingCell{cell.Value, index})
		}
		translations, err := translateNativeMasked(ctx, masked, tokens, target, drafter)
		if errors.Is(err, aidraft.ErrDraftingUnavailable) {
			work.Omissions[bi] = append(work.Omissions[bi], "Dynamic localization into "+target+" is unavailable. Supplied template wording is preserved in "+target+"; inserted source text remains in its recorded language.")
		} else if err != nil {
			return fmt.Errorf("book%d dynamic localization: %w", bi+1, err)
		} else {
			for _, cell := range pending {
				*cell.value = translations[cell.index]
			}
		}
		for i, key := range keys {
			req.Modules[key] = values[i]
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if n.book2SignoffCount > 0 {
		blocks := work.Books[1].Modules["B2-56"].Blocks
		if len(blocks) < n.book2SignoffCount {
			return fmt.Errorf("Book 2 sign-off source is unavailable")
		}
		n.book2SignoffLocalizedHash = nativeObjectHash(blocks[len(blocks)-n.book2SignoffCount:])
	}
	for _, request := range work.Books {
		for code, module := range request.Modules {
			if err := module.ValidateDisplayOmissions(code); err != nil {
				return err
			}
		}
	}
	n.Books, n.Omissions = work.Books, work.Omissions
	return nil
}

func translateProtectedTexts(ctx context.Context, originals []string, target string, drafter aidraft.Drafter) ([]string, error) {
	return translateProtectedWith(ctx, originals, target, drafter, nativeProtected)
}

func translateProtectedWith(ctx context.Context, originals []string, target string, drafter aidraft.Drafter, protected *regexp.Regexp) ([]string, error) {
	masked := make([]string, len(originals))
	tokens := make([][]string, len(originals))
	for i, text := range originals {
		var err error
		masked[i], tokens[i], _, err = nativeProtect(text, protected, nil)
		if err != nil {
			return nil, err
		}
	}
	return translateNativeMasked(ctx, masked, tokens, target, drafter)
}

func translateNativeMasked(ctx context.Context, masked []string, tokens [][]string, target string, drafter aidraft.Drafter) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(masked) == 0 {
		return nil, nil
	}
	translations := make([]string, len(masked))
	translateBatch := func(start int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		end := min(start+translateBatchSize, len(masked))
		out, err := drafter.TranslateTexts(ctx, aidraft.TranslateRequest{TargetLanguage: target, Texts: masked[start:end]})
		if err != nil {
			return err
		}
		if len(out.Texts) != end-start {
			return fmt.Errorf("returned %d of %d values", len(out.Texts), end-start)
		}
		for j, text := range out.Texts {
			idx := start + j
			restored, err := nativeRestore(text, tokens[idx])
			if err != nil {
				return err
			}
			translations[idx] = restored
		}
		return nil
	}
	if err := translateBatch(0); err != nil {
		return nil, err
	}
	remaining := (len(masked) - 1) / translateBatchSize
	errs := make([]error, remaining)
	draftConcurrently(ctx, remaining, func(_ context.Context, i int) { errs[i] = translateBatch((i + 1) * translateBatchSize) })
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	return translations, nil
}

func nativeSourceIndexTitles(blocks []bookdocx.Block, n *NativeSet) {
	for _, block := range blocks {
		if block.Table == nil {
			continue
		}
		for _, row := range block.Table.Rows {
			if len(row) != 4 {
				continue
			}
			if locale := n.SourceLocales[row[0]]; locale != nil {
				for _, text := range locale.Texts {
					if text.Field == "title" && row[1] == text.English {
						row[1] = text.Text
					}
				}
			}
		}
	}
}

func nativeVerbatim(text string) bool {
	if label, _, ok := strings.Cut(text, ":"); ok && !strings.Contains(label, " ") && strings.Contains(label, "_") {
		return true
	}
	if strings.HasPrefix(text, "Source:") || strings.HasPrefix(text, "Allergen_Tags:") || strings.HasPrefix(text, "Clinical_Tag:") {
		return true
	}
	if strings.Contains(text, "Source review status") || strings.Contains(text, "Draft") || strings.Contains(text, "Provisional") || strings.Contains(text, "PASS") || strings.Contains(text, "BLOCKED") || strings.Contains(text, "NOT SELECTABLE") {
		return true
	}
	return !strings.ContainsAny(text, " \t\n") && nativeProtected.FindString(text) == text
}

func nativeTextCells(blocks []bookdocx.Block) []*string {
	var cells []*string
	for i := range blocks {
		if p := blocks[i].Paragraph; p != nil {
			for j := range p.Runs {
				cells = append(cells, &p.Runs[j].Text)
			}
		}
		if t := blocks[i].Table; t != nil {
			for j := range t.Rows {
				// Source status and identity values remain verbatim beside their labels.
				verbatim := len(t.Rows[j]) == 2 && (strings.Contains(t.Rows[j][0], "_") || strings.Contains(t.Rows[j][0], "status") || strings.Contains(t.Rows[j][0], "Status") || strings.Contains(t.Rows[j][0], "Quality") || strings.Contains(t.Rows[j][0], "SHA256") || t.Rows[j][0] == "Name" || t.Rows[j][0] == "Workbook" || t.Rows[j][0] == "Source")
				for k := range t.Rows[j] {
					if verbatim && k == 1 {
						continue
					}
					if len(t.Rows[j]) == 4 && k == 3 && strings.Contains(t.Rows[j][2], "_") {
						continue
					}
					cells = append(cells, &t.Rows[j][k])
				}
			}
		}
	}
	return cells
}

func nativeProtectedFor(n *NativeSet, language string) *regexp.Regexp {
	protected := nativeProtected
	if language == "bn" && len(n.SourceLocales) > 0 {
		var supplied []string
		seen := map[string]bool{}
		for _, locale := range n.SourceLocales {
			for _, text := range locale.Texts {
				value := text.Presented()
				if value != "" && !seen[value] {
					supplied = append(supplied, value)
					seen[value] = true
				}
			}
		}
		sort.Slice(supplied, func(i, j int) bool { return len(supplied[i]) > len(supplied[j]) })
		for i := range supplied {
			supplied[i] = regexp.QuoteMeta(supplied[i])
		}
		if len(supplied) > 0 {
			protected = regexp.MustCompile(strings.Join(supplied, "|") + "|" + nativeProtected.String())
		}
	}
	return protected
}
