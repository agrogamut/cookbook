package book

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"html"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/bookmasters"
)

const ReaderLayoutVersion = "compact-fields-v9"

type ReaderOptions struct {
	Book1               *Book1
	Book2               *Book2
	Book1SourceContract Book1SourceContract
	ExpectedBook        int
	ExpectedLanguage    string
	ExpectedChildID     *string                     `json:"-"`
	PairedReferences    *PairedReferenceExpectation `json:"-"`
	Book2Signoff        *Book2SignoffExpectation    `json:"-"`
}

type Book1SourceContract uint8

const (
	Book1SourceCurrent Book1SourceContract = iota
	Book1SourceLegacyUnbound
)

func book1FixedSourceRequired(options ReaderOptions) (bool, error) {
	switch options.Book1SourceContract {
	case Book1SourceCurrent:
		return true, nil
	case Book1SourceLegacyUnbound:
		return false, nil
	default:
		return false, fmt.Errorf("unknown Book 1 source contract")
	}
}

func validateReaderIdentity(book int, language string, options ReaderOptions) error {
	current, err := book1FixedSourceRequired(options)
	if err != nil {
		return err
	}
	if !current {
		return nil
	}
	if (options.ExpectedBook != 1 && options.ExpectedBook != 2) || options.ExpectedBook != book || options.ExpectedLanguage == "" || options.ExpectedLanguage != language {
		return fmt.Errorf("reader output does not match its expected book and language")
	}
	return nil
}

func validateReaderContext(options ReaderOptions) error {
	current, err := book1FixedSourceRequired(options)
	if err != nil {
		return err
	}
	if options.Book2 != nil && (current || fallbackBookHasProof(*options.Book2)) {
		if err := validateFallbackBook(*options.Book2, options.ExpectedChildID, false); err != nil {
			return err
		}
	}
	if !current {
		return nil
	}
	if options.ExpectedLanguage == "" {
		return fmt.Errorf("reader generation language is unavailable")
	}
	switch options.ExpectedBook {
	case 1:
		if options.Book1 == nil || options.Book1.Metadata.Language != options.ExpectedLanguage {
			return fmt.Errorf("reader Book 1 generation metadata does not match its expected language")
		}
	case 2:
		if options.Book2 == nil || options.Book2.Metadata.Language != options.ExpectedLanguage {
			return fmt.Errorf("reader Book 2 generation metadata does not match its expected language")
		}
	default:
		return fmt.Errorf("reader generation context has an unknown book")
	}
	return nil
}

func validateReaderMaster(content bookdocx.ReaderDocument, options ReaderOptions) error {
	current, err := book1FixedSourceRequired(options)
	if err != nil {
		return err
	}
	if !current || options.ExpectedBook != 1 {
		return nil
	}
	if content.Version != "v1" {
		return fmt.Errorf("reader Book 1 source version is unavailable")
	}
	_, master, err := bookmasters.Read(options.ExpectedBook, options.ExpectedLanguage, "v1")
	if err != nil {
		return fmt.Errorf("reader Book 1 source master: %w", err)
	}
	if content.TemplateSHA256 != master.SHA256 {
		return fmt.Errorf("reader Book 1 source master does not match")
	}
	return nil
}

type ReaderResult struct {
	preparation      *readerPreparation
	Navigation       *NavigationAudit
	RawDocument      *bookdocx.ReaderDocument `json:"-"`
	PreparedDocument *bookdocx.ReaderDocument `json:"-"`
	bookdocx.Result
	HTML             []byte
	LayoutVersion    string
	DOCXAvailability ReaderDOCXAvailability
	SourceDOCXSHA256 string
	SourceDOCXBytes  int
}

type readerView struct {
	Options       ReaderOptions
	Cover         any
	Content       template.HTML
	Book          int
	LayoutVersion string
}

type readerBook1Cover struct {
	*Book1
	SectionCount int
}

type readerBook2Cover struct {
	*Book2
	RecipeCount int
}

func readerCover(content bookdocx.ReaderDocument, options ReaderOptions) any {
	sections := 0
	ids := map[string]struct{}{}
	for _, node := range content.Nodes {
		if node.Module == nil || !readerModuleHasContent(node.Module.Content) {
			continue
		}
		sections++
		for _, entry := range node.Module.Content.Entries {
			ids[entry.ID+"\x00"+entry.SourceKey] = struct{}{}
		}
	}
	if content.Book == 1 {
		// Sections here are printed content modules, not the master's numbered Parts.
		return readerBook1Cover{Book1: options.Book1, SectionCount: sections}
	}
	return readerBook2Cover{Book2: options.Book2, RecipeCount: len(ids)}
}

// RenderReader measures local pages only. Cross-book pages require FinalizeReaderPair.
func RenderReader(ctx context.Context, request bookdocx.Request, options ReaderOptions) (ReaderResult, error) {
	result, err := PrepareReader(ctx, request, options)
	if err != nil {
		return ReaderResult{}, err
	}
	meta, err := readerMetadata(result.Book, result.Language, options)
	if err != nil {
		return ReaderResult{}, err
	}
	footer, err := readerFooter(meta)
	if err != nil {
		return ReaderResult{}, err
	}
	if options.Book1SourceContract == Book1SourceLegacyUnbound {
		browser, err := sharedBrowser()
		if err != nil {
			return ReaderResult{}, err
		}
		result.PDF, err = printIn(ctx, browser, result.HTML, meta, footer)
		if err != nil {
			return ReaderResult{}, err
		}
		if len(result.PDF) > bookdocx.MaxPDFBytes {
			return ReaderResult{}, fmt.Errorf("reader PDF exceeds size limit")
		}
		result.Omissions = append(append([]bookdocx.Omission(nil), result.Omissions...), bookdocx.Omission{Module: "navigation", Reason: "Page references are unavailable for the legacy unbound source contract."})
		return result, nil
	}
	navigation, err := nativeNavigation(*result.PreparedDocument, options)
	if err != nil {
		return ReaderResult{}, err
	}
	navigation, err = bindNativeNavigationPurposes(result.HTML, navigation, *result.PreparedDocument, options)
	if err != nil {
		return ReaderResult{}, err
	}
	result.HTML, err = applyNavigationOccurrences(result.HTML, *result.PreparedDocument, false, options)
	if err != nil {
		return ReaderResult{}, err
	}
	result.HTML, err = applyNativeNavigationMode(result.HTML, navigation, false)
	if err != nil {
		return ReaderResult{}, err
	}
	navigation.PairKey = fmt.Sprintf("standalone-%x", sha256.Sum256(result.HTML))
	labels, err := newParentLabels(options)
	if err != nil {
		return ReaderResult{}, err
	}
	browser, err := sharedBrowser()
	if err != nil {
		return ReaderResult{}, err
	}
	result.PDF, result.Navigation, err = printSingleNavigation(ctx, result.HTML, navigation, func(ctx context.Context, _ int, body []byte) ([]byte, error) {
		if err := validateParentHTML(body, labels); err != nil {
			return nil, err
		}
		return printIn(ctx, browser, body, meta, footer)
	}, measureNavigationPDF)
	if err != nil {
		return ReaderResult{}, err
	}
	var pages [2]navigationPages
	pages[result.Book-1] = result.Navigation.Pages
	result.HTML, err = fillNavigationPages(result.HTML, pages, false)
	if err != nil {
		return ReaderResult{}, err
	}
	if len(navigation.References) > 0 {
		result.Omissions = append(append([]bookdocx.Omission(nil), result.Omissions...), bookdocx.Omission{Module: "navigation", Reason: "Cross-book page numbers are unavailable in a standalone print; named recipe references are retained. Generate the pair together for page references."})
	}
	return result, nil
}

// PrepareReader completes source validation and display projection without printing.
func PrepareReader(ctx context.Context, request bookdocx.Request, options ReaderOptions) (ReaderResult, error) {
	if err := validateReaderIdentity(request.Book, request.Language, options); err != nil {
		return ReaderResult{}, err
	}
	if err := validateReaderContext(options); err != nil {
		return ReaderResult{}, err
	}
	if request.Book == 1 {
		if err := validateParentOpeningSources(options.Book1, options.Book1SourceContract != Book1SourceLegacyUnbound); err != nil {
			return ReaderResult{}, err
		}
	}
	if err := validatePairedReferences(request.RecipeReferences, options); err != nil {
		return ReaderResult{}, err
	}
	content, err := bookdocx.ReadContent(ctx, request)
	if err != nil {
		return ReaderResult{}, fmt.Errorf("reader content: %w", err)
	}
	if err := validateReaderIdentity(content.Book, content.Language, options); err != nil {
		return ReaderResult{}, err
	}
	if err := validateReaderMaster(content, options); err != nil {
		return ReaderResult{}, err
	}
	if err := validatePairedReferences(content.RecipeReferences, options); err != nil {
		return ReaderResult{}, err
	}
	if err := validateResponsiveSource(content, options); err != nil {
		return ReaderResult{}, err
	}
	if err := validateToiletMedicalSource(content, options); err != nil {
		return ReaderResult{}, err
	}
	if err := validateOralCareForms(content, options); err != nil {
		return ReaderResult{}, err
	}
	if err := validateSwallowingSource(content); err != nil {
		return ReaderResult{}, err
	}
	if err := validateGrowthLog(content); err != nil {
		return ReaderResult{}, err
	}
	if err := validateCalculatedGrowth(content, options); err != nil {
		return ReaderResult{}, err
	}
	if err := validateWHOChartSource(content, options); err != nil {
		return ReaderResult{}, err
	}
	if err := validateDentalSource(content, options); err != nil {
		return ReaderResult{}, err
	}
	if err := validateObservationSource(content, options); err != nil {
		return ReaderResult{}, err
	}
	if err := validateFeedingCueSource(content); err != nil {
		return ReaderResult{}, err
	}
	if err := validateFixedMealtimeSource(content, options); err != nil {
		return ReaderResult{}, err
	}
	feedingClaims := fixedMealtimeClaims(content)
	if err := validateSleepSource(content, options); err != nil {
		return ReaderResult{}, err
	}
	sleepBindings := sleepSourceBindings(content)
	if err := validateBook1SafetySource(content, options); err != nil {
		return ReaderResult{}, err
	}
	if err := validateFixedGuidance(content, options); err != nil {
		return ReaderResult{}, err
	}
	fixedSourceBound := fixedGuidanceDocumentHasSource(content)
	if err := validatePlannerSource(content, options, plannerRaw); err != nil {
		return ReaderResult{}, err
	}
	if err := validateBook1FixedDailySource(content, options); err != nil {
		return ReaderResult{}, err
	}
	fixedDailyClaimed := fixedDailyDocumentClaimsSource(content)
	rawContent := rawReaderSnapshot(content)
	content, err = prepareObservationReader(content, options, PrepareParentReader)
	if err != nil {
		return ReaderResult{}, err
	}
	if err := validatePairedReferences(content.RecipeReferences, options); err != nil {
		return ReaderResult{}, err
	}
	if err := validateFixedMealtimePrepared(content, options, feedingClaims); err != nil {
		return ReaderResult{}, err
	}
	if err := validateBook1SafetyProjection(content, options, true); err != nil {
		return ReaderResult{}, err
	}
	if err := validatePreparedFixedGuidance(content, options, fixedSourceBound); err != nil {
		return ReaderResult{}, err
	}
	if err := validatePreparedOralCareForms(content, options); err != nil {
		return ReaderResult{}, err
	}
	if err := validateToiletMedicalProjection(content, options, true); err != nil {
		return ReaderResult{}, err
	}
	if err := validatePlannerSource(content, options, plannerPrepared); err != nil {
		return ReaderResult{}, err
	}
	if err := validateBook1FixedDailyPrepared(content, options, fixedDailyClaimed); err != nil {
		return ReaderResult{}, err
	}
	var out bytes.Buffer
	if err := renderPreparedParentHTML(&out, content, options, sleepBindings); err != nil {
		return ReaderResult{}, err
	}
	if _, err := readerMetadata(content.Book, content.Language, options); err != nil {
		return ReaderResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return ReaderResult{}, err
	}
	availability, sourceHash, sourceBytes, err := applyReaderDOCXBoundary(&content)
	if err != nil {
		return ReaderResult{}, err
	}
	result := ReaderResult{Result: bookdocx.Result{Document: content.Document}, HTML: out.Bytes(), LayoutVersion: ReaderLayoutVersion, RawDocument: &rawContent, PreparedDocument: &content, DOCXAvailability: availability, SourceDOCXSHA256: sourceHash, SourceDOCXBytes: sourceBytes}
	if options.Book1SourceContract == Book1SourceLegacyUnbound {
		return result, nil
	}
	return sealReaderPreparation(result, options)
}

func rawReaderSnapshot(content bookdocx.ReaderDocument) bookdocx.ReaderDocument {
	content.DOCX = nil
	content.Omissions = append([]bookdocx.Omission(nil), content.Omissions...)
	return content
}

func readerMetadata(book int, language string, options ReaderOptions) (Metadata, error) {
	var meta Metadata
	switch {
	case book == 1 && options.Book1 != nil:
		meta = options.Book1.Metadata
	case book == 2 && options.Book2 != nil:
		meta = options.Book2.Metadata
	default:
		return Metadata{}, fmt.Errorf("reader requires book %d presentation metadata", book)
	}
	meta.Language = language
	copy, err := readerLocale(language)
	if err != nil {
		return Metadata{}, err
	}
	meta.Title = readerCopyTitle(meta.Title, copy)
	return meta, nil
}

func RenderReaderHTML(w io.Writer, content bookdocx.ReaderDocument, options ReaderOptions) error {
	if err := validateReaderIdentity(content.Book, content.Language, options); err != nil {
		return err
	}
	if err := validateReaderContext(options); err != nil {
		return err
	}
	if content.Book == 1 {
		if err := validateParentOpeningSources(options.Book1, options.Book1SourceContract != Book1SourceLegacyUnbound); err != nil {
			return err
		}
	}
	if err := validateReaderMaster(content, options); err != nil {
		return err
	}
	if err := validatePairedReferences(content.RecipeReferences, options); err != nil {
		return err
	}
	if err := validateResponsiveSource(content, options); err != nil {
		return err
	}
	if err := validateToiletMedicalSource(content, options); err != nil {
		return err
	}
	if err := validateOralCareForms(content, options); err != nil {
		return err
	}
	if err := validateSwallowingSource(content); err != nil {
		return err
	}
	if err := validateGrowthLog(content); err != nil {
		return err
	}
	if err := validateCalculatedGrowth(content, options); err != nil {
		return err
	}
	if err := validateWHOChartSource(content, options); err != nil {
		return err
	}
	if err := validateDentalSource(content, options); err != nil {
		return err
	}
	if err := validateObservationSource(content, options); err != nil {
		return err
	}
	if err := validateFeedingCueSource(content); err != nil {
		return err
	}
	if err := validateFixedMealtimeSource(content, options); err != nil {
		return err
	}
	feedingClaims := fixedMealtimeClaims(content)
	if err := validateSleepSource(content, options); err != nil {
		return err
	}
	sleepBindings := sleepSourceBindings(content)
	if err := validateBook1SafetySource(content, options); err != nil {
		return err
	}
	if err := validateFixedGuidance(content, options); err != nil {
		return err
	}
	fixedSourceBound := fixedGuidanceDocumentHasSource(content)
	if err := validatePlannerSource(content, options, plannerRaw); err != nil {
		return err
	}
	if err := validateBook1FixedDailySource(content, options); err != nil {
		return err
	}
	fixedDailyClaimed := fixedDailyDocumentClaimsSource(content)
	prepared, err := prepareObservationReader(content, options, PrepareParentReader)
	if err != nil {
		return err
	}
	if err := validatePairedReferences(prepared.RecipeReferences, options); err != nil {
		return err
	}
	if err := validateFixedMealtimePrepared(prepared, options, feedingClaims); err != nil {
		return err
	}
	if err := validateBook1SafetyProjection(prepared, options, true); err != nil {
		return err
	}
	if err := validatePreparedFixedGuidance(prepared, options, fixedSourceBound); err != nil {
		return err
	}
	if err := validatePreparedOralCareForms(prepared, options); err != nil {
		return err
	}
	if err := validateToiletMedicalProjection(prepared, options, true); err != nil {
		return err
	}
	if err := validatePlannerSource(prepared, options, plannerPrepared); err != nil {
		return err
	}
	if err := validateBook1FixedDailyPrepared(prepared, options, fixedDailyClaimed); err != nil {
		return err
	}
	return renderPreparedParentHTML(w, prepared, options, sleepBindings)
}

func prepareObservationReader(content bookdocx.ReaderDocument, options ReaderOptions, prepare func(bookdocx.ReaderDocument, ReaderOptions) (bookdocx.ReaderDocument, error)) (bookdocx.ReaderDocument, error) {
	claim := observationSourceClaimed(content)
	prepared, err := prepare(content, options)
	if err != nil {
		return bookdocx.ReaderDocument{}, err
	}
	if err := validatePreparedObservationSource(prepared, options, claim); err != nil {
		return bookdocx.ReaderDocument{}, err
	}
	return prepared, nil
}

func renderPreparedParentHTML(w io.Writer, content bookdocx.ReaderDocument, options ReaderOptions, sleepBindings [2]bool) error {
	if err := validateDentalSource(content, options); err != nil {
		return err
	}
	if err := validatePreparedSleepBindings(content, options, sleepBindings); err != nil {
		return err
	}
	if err := validateReaderDisplayOmissions(content); err != nil {
		return err
	}
	labels, err := newParentLabels(options)
	if err != nil {
		return err
	}
	display, err := projectReaderNotices(content, labels)
	if err != nil {
		return err
	}
	var out bytes.Buffer
	if err := renderReaderDocument(&out, projectRecipeLists(display), options); err != nil {
		return err
	}
	return writeParentHTML(w, out.Bytes(), labels)
}

func renderReaderDocument(w io.Writer, content bookdocx.ReaderDocument, options ReaderOptions) error {
	copy, err := readerLocale(content.Language)
	if err != nil {
		return err
	}
	if options.Book1 != nil {
		b := *options.Book1
		b.Child.AgeLabel = readerCopyAge(b.Child.AgeLabel, copy)
		b.Metadata.Title = readerCopyTitle(b.Metadata.Title, copy)
		if b.Metadata.Logo == "" {
			b.Metadata.Logo = logoDataURI
		}
		options.Book1 = &b
	}
	if options.Book2 != nil {
		b := *options.Book2
		b.Child.AgeLabel = readerCopyAge(b.Child.AgeLabel, copy)
		b.Metadata.Title = readerCopyTitle(b.Metadata.Title, copy)
		if b.Metadata.Logo == "" {
			b.Metadata.Logo = logoDataURI
		}
		options.Book2 = &b
	}
	meta, err := readerMetadata(content.Book, content.Language, options)
	if err != nil {
		return err
	}
	css, err := templateFS.ReadFile("templates/tokens.css")
	if err != nil {
		return err
	}
	overlay, err := templateFS.ReadFile("templates/reader.css")
	if err != nil {
		return err
	}
	presentation, err := templateFS.ReadFile("templates/reader-samples.css")
	if err != nil {
		return err
	}
	funcs := template.FuncMap{
		"readerImprint": func(c renderContext) renderContext { c.Data = c.Data.(readerView).Options.Book2; return c },
		"readerCopy":    func(key string) (string, error) { return readerCopyText(copy, key) },
	}
	t, err := template.New("base.html").Funcs(templateFuncs).Funcs(funcs).ParseFS(templateFS, "templates/base.html")
	if err != nil {
		return err
	}
	for _, path := range []string{"templates/book1/cover.html", "templates/book1/end.html", "templates/book2/cover.html", "templates/book2/end.html"} {
		source, err := templateFS.ReadFile(path)
		if err != nil {
			return err
		}
		localized, err := readerCopyTemplate(path, source)
		if err != nil {
			return err
		}
		if _, err = t.Parse(localized); err != nil {
			return err
		}
	}
	if _, err = t.ParseFS(templateFS, "templates/reader.html"); err != nil {
		return err
	}
	view := readerView{Options: options, Cover: readerCover(content, options), Content: readerBody(content, copy, options), Book: content.Book, LayoutVersion: ReaderLayoutVersion}
	bookClass := fmt.Sprintf("book%d", content.Book)
	name := ""
	if content.Book == 1 && options.Book1 != nil {
		name = options.Book1.Child.DisplayName
	} else if content.Book == 2 && options.Book2 != nil {
		name = options.Book2.Child.DisplayName
	}
	if utf8.RuneCountInString(name) > 45 {
		bookClass += " reader-cover-longest-name"
	} else if utf8.RuneCountInString(name) > 20 {
		bookClass += " reader-cover-long-name"
	}
	sleepCSS := ""
	if content.Book == 1 {
		sleepCSS = sleepSourceCSS
	}
	render := renderContext{Metadata: meta, BookClass: bookClass, CSS: template.CSS(string(css) + "\n" + string(overlay) + swallowingReaderCSS + growthLogCSS + feedingCueReaderCSS + sleepCSS + string(presentation)), FontFaces: fontFacesCSS, Watermark: watermarkDataURI, Data: view}
	if err = t.ExecuteTemplate(w, "base.html", render); err != nil {
		return fmt.Errorf("render reader: %w", err)
	}
	return nil
}

func readerFooter(meta Metadata) (string, error) {
	copy, err := readerLocale(meta.Language)
	if err != nil {
		return "", err
	}
	family := "'Noto Sans',sans-serif"
	if meta.Language == "bn" {
		family = "'Noto Sans','Noto Sans Bengali',sans-serif"
	} else if meta.Language == "hi" {
		family = "'Noto Sans','Noto Sans Devanagari',sans-serif"
	}
	return fmt.Sprintf(`<div style="font-size:10pt;width:100%%;padding:0 20mm;display:flex;gap:4mm;justify-content:space-between;align-items:baseline;font-family:%s;color:#5a5a5a"><span style="overflow-wrap:anywhere">MadamGY &middot; %s %s</span><span class="pageNumber" style="flex:none;color:#1a1a1a"></span></div>`, family, html.EscapeString(copy["footer_generated"]), meta.GenerationDate.Format("2006-01-02")), nil
}

func readerRuns(p bookdocx.Paragraph) string {
	var out strings.Builder
	for _, r := range p.Runs {
		if r.Bold {
			out.WriteString("<strong>")
		}
		if r.Italic {
			out.WriteString("<em>")
		}
		out.WriteString(html.EscapeString(r.Text))
		if r.Italic {
			out.WriteString("</em>")
		}
		if r.Bold {
			out.WriteString("</strong>")
		}
	}
	return out.String()
}

func readerBody(d bookdocx.ReaderDocument, copy map[string]string, readerOptions ...ReaderOptions) template.HTML {
	context := readerBlockContext{language: d.Language, recipes: map[string]bool{}, recipeTitles: map[string]string{}}
	for _, node := range d.Nodes {
		if node.Module != nil {
			for _, title := range node.Module.Title {
				context.recipeTitles[node.Module.Code] += readerRuns(title.Paragraph)
			}
			for _, entry := range node.Module.Content.Entries {
				context.recipes[entry.ID] = true
			}
		}
	}
	var out strings.Builder
	lastHeading := -1
	contexts := map[int]int{}
	for i, n := range d.Nodes {
		if n.Paragraph != nil && n.Paragraph.Style == "Heading1" {
			lastHeading = i
		}
		if n.Table != nil && n.Table.ContextParagraphs > 0 && i >= n.Table.ContextParagraphs {
			contexts[i-n.Table.ContextParagraphs] = i
		}
	}
	formEnd := -1
	contextEnd := -1
	for i, n := range d.Nodes {
		if i <= contextEnd {
			continue
		}
		if end, ok := contexts[i]; ok {
			readerFixedTable(&out, *d.Nodes[end].Table, d.Nodes[i:end])
			contextEnd = end
			continue
		}
		if p := n.Paragraph; p != nil && p.Style == "Heading2" {
			end := i
			for end+1 < len(d.Nodes) && readerWritingLine(d.Nodes[end+1].Paragraph) {
				end++
			}
			if count := end - i; count > 0 && count <= 10 {
				out.WriteString(`<div class="reader-writing-form">`)
				formEnd = end
			}
		}
		if p := n.Paragraph; p != nil {
			tag, class := "p", ""
			switch p.Style {
			case "Title":
				tag, class = "h1", "reader-title"
			case "Heading1":
				tag = "h2"
				major := i == lastHeading
				for _, next := range d.Nodes[i+1:] {
					if next.Paragraph != nil && next.Paragraph.Style == "Heading1" {
						break
					}
					if next.Module != nil {
						major = true
						break
					}
				}
				if major {
					class = "reader-chapter"
				}
			case "Heading2":
				tag = "h3"
			case "ListBullet":
				class = "reader-bullet"
			}
			line := ""
			if i <= formEnd {
				line = readerWritingRule(*p)
			}
			if line != "" {
				out.WriteString(line)
			} else if strings.TrimSpace(parentBook2Runs(p.Runs)) != "" {
				fmt.Fprintf(&out, `<%s class="%s"%s>%s</%s>`, tag, class, readerSlotAttributes(p.SourceSlot, "fixed"), readerRuns(p.Paragraph), tag)
			}
		}
		if i == formEnd {
			out.WriteString("</div>")
			formEnd = -1
		}
		if t := n.Table; t != nil {
			if len(t.Rows) == 1 && len(t.Rows[0].Cells) == 3 && i+1 < len(d.Nodes) && d.Nodes[i+1].Module != nil {
				continue
			}
			readerFixedTable(&out, *t, nil)
		}
		if m := n.Module; m != nil {
			if !readerModuleHasContent(m.Content) {
				continue
			}
			blocks := m.Content.Blocks
			if d.Book == 2 && m.Code == "B2-56" {
				start := -1
				for j, block := range blocks {
					if block.Role == "signoff-heading" {
						start = j
						break
					}
				}
				if start < 0 {
					continue
				}
				blocks = blocks[start:]
			}
			if readerFixedMealtimeModule(&out, *m, copy, context) {
				continue
			}
			if readerSleepForms(&out, *m, copy, context) {
				continue
			}
			if readerDentalSource(&out, *m, copy, context) {
				continue
			}
			if readerPlannerModule(&out, *m, copy, context) {
				continue
			}
			if readerBook1SafetySourceModule(&out, *m, copy, context) {
				continue
			}
			if readerGrowthLog(&out, *m, copy, context) {
				continue
			}
			if readerFeedingCueModule(&out, *m, copy, context) {
				continue
			}
			if readerOralCareForms(&out, *m, copy, context) {
				continue
			}
			if readerSwallowingModule(&out, *m, copy, context) {
				continue
			}
			if readerResponsiveModule(&out, *m, copy, context) {
				continue
			}
			var title strings.Builder
			for _, p := range m.Title {
				title.WriteString(readerRuns(p.Paragraph))
			}
			heading := "<span" + readerSlotAttributes(m.Code+".title", "module-title") + ">" + title.String() + "</span>"
			if d.Book == 2 && m.Code == "B2-56" {
				heading = map[string]string{"en": "Sign-off", "bn": "স্বাক্ষর", "hi": "हस्ताक्षर"}[d.Language]
			}
			out.WriteString(`<section class="reader-module" data-module="` + html.EscapeString(m.Code) + `"` + readerSlotAttributes(m.Code, "module") + `>`)
			subject := ""
			tableClass := ""
			if d.Book == 2 && m.Code == "B2-56" {
				tableClass = " reader-signoff-context"
			}
			if d.Book == 2 && m.Code == "B2-56" && len(readerOptions) > 0 && readerOptions[0].Book2 != nil {
				name := readerOptions[0].Book2.Child.DisplayName
				if name != "" {
					subject = "<p>" + html.EscapeString(name) + "</p>"
				}
			}
			fmt.Fprintf(&out, `<table class="reader-context reader-module-context%s"><thead><tr><th><h3>%s</h3>%s</th></tr></thead><tbody%s>`, tableClass, heading, subject, readerSlotAttributes(m.Code+".output.blocks", "module-output"))
			if m.Content.Gap != "" {
				readerRow(&out, "<p"+readerSlotAttributes(m.Code+".output.gap", "gap")+">"+html.EscapeString(m.Content.Gap)+"</p>")
			}
			readerBlocks(&out, blocks, m.Code, copy, context)
			out.WriteString("</tbody></table>")
			for entryIndex, e := range m.Content.Entries {
				ref := readerPairEntry(d.RecipeReferences, m.Code, entryIndex, e)
				out.WriteString(`<div class="reader-recipe-start"></div><article class="recipe reader-recipe" data-recipe="` + html.EscapeString(e.ID) + `"` + readerSlotAttributes(m.Code+".output.entry/"+url.PathEscape(e.ID), "entry") + `>`)
				head := ""
				blocks := e.Blocks
				if len(blocks) > 0 && blocks[0].Paragraph != nil {
					head += `<div class="recipe-head"><h2>` + readerRuns(*blocks[0].Paragraph) + `</h2></div>`
					blocks = blocks[1:]
				}
				if ref != nil {
					head = fmt.Sprintf(`<div class="recipe-head" id="selected-recipe-%d"><h2>%s</h2></div>`, ref.Number, html.EscapeString(ref.Title))
				}
				fmt.Fprintf(&out, `<table class="reader-context reader-recipe-context"><thead><tr><th>%s</th></tr></thead><tbody>`, head)
				if ref != nil {
					readerRow(&out, readerPairReturn(*ref))
				}
				if len(blocks) > 0 && blocks[0].Paragraph != nil {
					readerRow(&out, `<div class="metastrip"><div class="metacell"><span class="value">`+readerRuns(*blocks[0].Paragraph)+`</span></div></div>`)
					blocks = blocks[1:]
				}
				readerBlocks(&out, blocks, m.Code, copy, context)
				out.WriteString("</tbody></table></article>")
			}
			out.WriteString("</section>")
		}
	}
	return template.HTML(out.String())
}

func readerFixedTable(out *strings.Builder, table bookdocx.ReaderTable, context []bookdocx.ReaderNode) {
	rows := func(rows []bookdocx.ReaderRow) {
		for _, row := range rows {
			if readerOmittedProvenanceRow(row) {
				continue
			}
			out.WriteString("<tr>")
			for _, cell := range row.Cells {
				out.WriteString("<td>")
				for _, p := range cell {
					if strings.TrimSpace(parentBook2Runs(p.Runs)) == "" {
						continue
					}
					out.WriteString("<p" + readerSlotAttributes(p.SourceSlot, "fixed") + ">" + readerRuns(p.Paragraph) + "</p>")
				}
				out.WriteString("</td>")
			}
			out.WriteString("</tr>")
		}
	}
	body := table.Rows
	if len(context) > 0 {
		out.WriteString(`<table class="reader-fixed reader-fixed-context"><colgroup>`)
		for range table.Rows[0].Cells {
			out.WriteString("<col>")
		}
		out.WriteString("</colgroup><thead>")
		fmt.Fprintf(out, `<tr class="reader-fixed-caption"><td colspan="%d">`, len(table.Rows[0].Cells))
		for i, node := range context {
			if strings.TrimSpace(parentBook2Runs(node.Paragraph.Runs)) == "" {
				continue
			}
			tag := "p"
			if i == 0 {
				tag = "h2"
			}
			fmt.Fprintf(out, `<%s class=""%s>%s</%s>`, tag, readerSlotAttributes(node.Paragraph.SourceSlot, "fixed"), readerRuns(node.Paragraph.Paragraph), tag)
		}
		out.WriteString("</td></tr>")
		rows(table.Rows[:1])
		out.WriteString("</thead><tbody>")
		body = table.Rows[1:]
	} else {
		out.WriteString(`<table class="reader-fixed"><tbody>`)
	}
	rows(body)
	out.WriteString("</tbody></table>")
}

func readerOmittedProvenanceRow(row bookdocx.ReaderRow) bool {
	for _, language := range []string{"en", "bn", "hi"} {
		if language != "en" && len(row.Cells) == 2 && len(row.Cells[0]) == 1 && len(row.Cells[1]) == 1 &&
			row.Cells[0][0].SourceSlot == "master/book2/"+language+"/v1/t12/r6/c1/p1" &&
			readerRuns(row.Cells[0][0].Paragraph) == "" && readerRuns(row.Cells[1][0].Paragraph) == "" {
			return true
		}
	}
	return false
}

func readerSlotAttributes(slot, region string) string {
	if slot == "" {
		return ""
	}
	escaped := html.EscapeString(slot)
	return ` id="` + escaped + `" data-slot="` + escaped + `" data-region="` + region + `"`
}

func readerWritingLine(p *bookdocx.ReaderParagraph) bool {
	if p == nil || p.Style != "" {
		return false
	}
	underscore := false
	for _, run := range p.Runs {
		for _, r := range run.Text {
			if r == '_' {
				underscore = true
				continue
			}
			if !unicode.IsSpace(r) && !unicode.IsDigit(r) && r != '.' {
				return false
			}
		}
	}
	return underscore
}

func readerContextStart(out *strings.Builder, heading, class string) {
	fmt.Fprintf(out, `<table class="reader-context %s"><thead><tr><th><h3>%s</h3></th></tr></thead><tbody>`, class, heading)
}

func readerRow(out *strings.Builder, body string) {
	if strings.TrimSpace(body) != "" {
		out.WriteString("<tr><td>" + body + "</td></tr>")
	}
}

type readerBlockContext struct {
	language     string
	recipes      map[string]bool
	recipeTitles map[string]string
}

func readerBlocks(out *strings.Builder, blocks []bookdocx.Block, code string, copy map[string]string, contexts ...readerBlockContext) {
	context := readerBlockContext{language: "en"}
	if len(contexts) > 0 {
		context = contexts[0]
	}
	if code == "B2-56" && readerProvenance(out, blocks, context) {
		return
	}
	for i := 0; i < len(blocks); i++ {
		b := blocks[i]
		if b.DisplayOmitted() || b.Source == "" && b.Role == "" && b.Paragraph != nil && !b.HasDisplayContent() {
			continue
		}
		if code == "B1-10" && b.Paragraph != nil && i+1 < len(blocks) && blocks[i+1].Image != nil && strings.HasPrefix(blocks[i+1].Source, "who-chart/") {
			readerRow(out, `<div class="reader-short-record"><p>`+readerRuns(*b.Paragraph)+readerOccurrenceMarker(b.RecipeOccurrences)+`</p>`+readerImage(*blocks[i+1].Image)+`</div>`)
			i++
			continue
		}
		if strings.HasPrefix(b.Source, book1FixedDailyPrefix) {
			if book1FixedDailyHeading(b) && i+1 < len(blocks) && blocks[i+1].Table != nil && strings.HasPrefix(blocks[i+1].Source, book1FixedDailyPrefix) {
				readerFixedDailyBlock(out, blocks[i+1], *b.Paragraph)
				i++
			} else {
				readerFixedDailyBlock(out, b)
			}
			continue
		}
		if readerToiletMedicalForm(out, blocks[i:]) {
			i++
			continue
		}
		if content, count := observationDisplay(blocks[i:]); count > 0 {
			readerRow(out, content)
			i += count - 1
			continue
		}
		if section, ok := strings.CutPrefix(b.Role, "recipe-section-"); ok {
			if title := context.recipeTitles["B2-"+section]; title != "" {
				out.WriteString(`<tr class="reader-recipe-section"><td><h3>` + title + `</h3></td></tr>`)
			}
		}
		if b.Role == "signoff-heading" {
			readerRow(out, readerSignoff(*b.Paragraph, *blocks[i+1].Table))
			i++
			continue
		}
		if b.Role == "recipe-reason-heading" {
			readerRow(out, readerIntro(*b.Paragraph, *blocks[i+1].Paragraph))
			i++
			continue
		}
		if b.Role == "intro-heading" {
			if code == "B1-62" && b.Paragraph != nil && strings.TrimSpace(parentBook2Runs(b.Paragraph.Runs)) == ":" && i+2 < len(blocks) && blocks[i+1].Role == "intro-body" && blocks[i+1].Paragraph != nil && parentBook2Runs(blocks[i+1].Paragraph.Runs) == "" && blocks[i+2].Role == "intro-body" && blocks[i+2].Paragraph != nil && parentBook2Runs(blocks[i+2].Paragraph.Runs) == "" {
				i += 2
				continue
			}
			var paragraphs []bookdocx.Paragraph
			for i+1 < len(blocks) && blocks[i+1].Role == "intro-body" {
				i++
				paragraphs = append(paragraphs, *blocks[i].Paragraph)
			}
			out.WriteString(`<tr class="reader-intro-row"><td>` + readerReferenceIntro(*b.Paragraph, paragraphs) + `</td></tr>`)
			continue
		}
		if b.Role == "stage-heading" {
			readerRow(out, readerStageTable(*b.Paragraph, *blocks[i+1].Table))
			i++
			continue
		}
		if b.Role == "writing-heading" {
			readerRow(out, readerWritingTable(*blocks[i+1].Table, *b.Paragraph))
			i++
			continue
		}
		if b.Role == "domain" {
			readerDomain(out, nil, *b.Table)
			continue
		}
		if b.Role == "domain-heading" {
			readerDomain(out, b.Paragraph, *blocks[i+1].Table)
			i++
			continue
		}
		if b.Role == "warning-heading" || b.Role == "note-heading" || b.Role == "tracker-warning-heading" {
			kind := strings.TrimSuffix(b.Role, "-heading")
			readerRow(out, readerCallout(kind, readerRuns(*b.Paragraph), readerRuns(*blocks[i+1].Paragraph)))
			i++
			continue
		}
		if b.Role == "safety-record" {
			row := append(append([]string(nil), b.Table.Rows[0]...), b.Table.Rows[1]...)
			headers := []string{"Safety practice", "Area", "Rule", "Status", "Evidence title", "Evidence authority", "Evidence year", "Source URL"}
			if code == "B2-07" && len(row) == len(headers) {
				row, headers = row[:4], headers[:4]
			}
			readerRow(out, readerDetailedRecord(headers, row))
			continue
		}
		if kind := readerRecordKind(code, b.Table); kind != "" {
			rows := append([][]string(nil), b.Table.Rows...)
			occurrences := map[int][]bookdocx.RecipeOccurrence{}
			for row, refs := range b.Table.RecipeOccurrences {
				occurrences[row] = refs
			}
			for i+1 < len(blocks) && kind != "index" && readerRecordKind(code, blocks[i+1].Table) == kind {
				i++
				for row, refs := range blocks[i].Table.RecipeOccurrences {
					occurrences[len(rows)+row] = refs
				}
				rows = append(rows, blocks[i].Table.Rows...)
			}
			headers := readerRecordLabels(context.language, kind)
			if kind == "index" {
				headers, rows = rows[0], rows[1:]
				occurrences = map[int][]bookdocx.RecipeOccurrence{}
				for row, refs := range b.Table.RecipeOccurrences {
					occurrences[row-1] = refs
				}
			}
			readerRow(out, readerRecordTable(kind, headers, rows, occurrences))
			continue
		}
		if code == "B1-50" && b.Paragraph != nil && i+1 < len(blocks) && blocks[i+1].Table != nil {
			t := blocks[i+1].Table
			if len(t.Rows) == 1 && len(t.Rows[0]) == 4 {
				var situation strings.Builder
				readerContextStart(&situation, readerRuns(*b.Paragraph), "illness reader-situation")
				row := t.Rows[0]
				var fields [][]string
				for j, key := range []string{"illness_action", "illness_monitor"} {
					fields = append(fields, []string{copy[key], row[j]})
				}
				if table := readerFieldTable(bookdocx.Table{KeyValue: true, Rows: fields}, ""); table != "" {
					readerRow(&situation, table)
				}
				if displayText(row[2]) != "" {
					readerRow(&situation, `<div class="callout warning"><h3>`+html.EscapeString(copy["illness_warning"])+`</h3><p>`+html.EscapeString(row[2])+`</p></div>`)
				}
				if displayText(row[3]) != "" {
					readerRow(&situation, `<p class="domain-limit">`+html.EscapeString(row[3])+`</p>`)
				}
				situation.WriteString("</tbody></table>")
				readerRow(out, situation.String())
				i++
				continue
			}
		}
		if b.Paragraph != nil && strings.TrimSpace(parentBook2Runs(b.Paragraph.Runs)) != "" {
			paragraph := "<p>" + readerRuns(*b.Paragraph) + readerOccurrenceMarker(b.RecipeOccurrences) + "</p>"
			if b.Source == fixedGuidancePrefix+"D316" || b.Source == fixedGuidancePrefix+"D318" || b.Source == fixedGuidancePrefix+"D321" || b.Source == fixedGuidancePrefix+"D323" {
				out.WriteString(`<tr class="reader-source-heading"><td>` + paragraph + `</td></tr>`)
			} else {
				readerRow(out, paragraph)
			}
		}
		if b.Image != nil {
			readerRow(out, readerImage(*b.Image))
		}
		if b.Table != nil {
			table := *b.Table
			if code == "B1-01" || code == "B2-01" {
				table.Rows = append([][]string(nil), table.Rows...)
				for row, cells := range table.Rows {
					if len(cells) == 2 && (cells[0] == "Recorded language" || code == "B1-01" && cells[0] == "Language") {
						if label := map[string]string{"en": "English", "bn": "বাংলা", "hi": "हिन्दी"}[cells[1]]; label != "" {
							table.Rows[row] = []string{cells[0], label}
						}
					}
				}
			}
			if strings.HasPrefix(b.Source, calculatedGrowthSource) && table.Header && len(table.Rows) > 1 {
				for rowIndex, row := range table.Rows[1:] {
					readerRow(out, `<div class="reader-short-record">`+readerDetailedRecord(table.Rows[0], row, tableRecipeOccurrences(table.RecipeOccurrences, rowIndex+1))+`</div>`)
				}
			} else if comparison, ok := readerStageComparison(table, code); ok {
				readerRow(out, comparison)
			} else {
				readerRow(out, readerTable(table))
			}
		}
	}
}

func readerImage(img bookdocx.Image) string {
	// Fill has already validated these bytes and dimensions.
	mime := img.MIMEType
	if mime == "" {
		mime = http.DetectContentType(img.Data)
	}
	uri := "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(img.Data)
	limits := ""
	if img.WidthTwips > 0 {
		limits += fmt.Sprintf("max-width:min(100%%,%.2fpt);", float64(img.WidthTwips)/20)
	}
	if img.HeightTwips > 0 {
		limits += fmt.Sprintf("max-height:min(180mm,%.2fpt);", float64(img.HeightTwips)/20)
	}
	return fmt.Sprintf(`<figure class="reader-upload"><img src="%s" alt="%s" style="%s"></figure>`, html.EscapeString(uri), html.EscapeString(img.Alt), limits)
}

func readerStageComparison(table bookdocx.Table, code string) (string, bool) {
	if (code != "B1-08" && code != "B1-26" && code != "B1-27") || !table.Header || table.Writable || len(table.Rows) < 2 {
		return "", false
	}
	headers := []string{"Stage", "Age", "Meals", "Texture", "Self-feeding", "Variety"}
	if len(table.Rows[0]) != len(headers) {
		return "", false
	}
	for i := range headers {
		if table.Rows[0][i] != headers[i] {
			return "", false
		}
	}
	var out strings.Builder
	out.WriteString(`<div class="reader-stage-comparison">`)
	for _, row := range table.Rows[1:] {
		if len(row) != len(headers) {
			return "", false
		}
		out.WriteString(readerDetailedRecord(headers, row))
	}
	out.WriteString(`</div>`)
	return out.String(), true
}

func readerIntro(heading, body bookdocx.Paragraph) string {
	return `<div class="reader-intro"><p class="reader-label">` + readerRuns(heading) + `</p><p>` + readerRuns(body) + `</p></div>`
}

func readerSignoff(heading bookdocx.Paragraph, table bookdocx.Table) string {
	return `<div class="reader-signoff"><p>` + readerRuns(heading) + `</p>` + readerWritingTable(table) + `</div>`
}

func readerCallout(kind, heading, body string) string {
	label, class := "Note", "callout"
	if kind == "warning" {
		label, class = "Warning", "callout warning"
	}
	if kind == "tracker-warning" {
		class = "callout warning"
	} else {
		heading = label + ": " + heading
	}
	return `<div class="` + class + `"><h3>` + heading + `</h3><p>` + body + `</p></div>`
}

// Module roles identify the native field contract without changing source text cells.
func readerRecordKind(code string, table *bookdocx.Table) string {
	if table == nil || len(table.Rows) == 0 || table.Writable {
		return ""
	}
	columns := len(table.Rows[0])
	for _, row := range table.Rows {
		if len(row) != columns {
			return ""
		}
	}
	if code >= "B2-16" && code <= "B2-33" && columns == 4 && len(table.Rows) > 1 {
		return "index"
	}
	if len(table.Rows) != 1 || table.Header {
		return ""
	}
	switch code {
	case "B1-07", "B1-54", "B1-58", "B2-06":
		if columns == 4 {
			return "safety"
		}
		if columns == 3 {
			return "reference"
		}
	case "B1-31", "B1-32", "B1-55":
		if columns == 3 {
			return "reference"
		}
	case "B1-63":
		if columns == 6 {
			return "citation"
		}
	}
	return ""
}

func readerRecordLabels(language, kind string) []string {
	labels := map[string]map[string][]string{
		"en": {"safety": {"Food or form", "Risk", "Action", "Applies to"}, "reference": {"Item", "Reference", "Note"}, "citation": {"Source", "Authority", "Reference", "URL", "Limitation", "Status"}, "provenance": {"Recipe", "Source and version"}},
		"bn": {"safety": {"খাবার বা ধরন", "ঝুঁকি", "করণীয়", "প্রযোজ্যতা"}, "reference": {"বিষয়", "তথ্যসূত্র", "নোট"}, "citation": {"উৎসের পরিচয়", "প্রতিষ্ঠান", "তথ্যসূত্র", "URL", "সীমাবদ্ধতা", "অবস্থা"}, "provenance": {"রেসিপির পরিচয়", "উৎস ও সংস্করণ"}},
		"hi": {"safety": {"खाद्य या रूप", "जोखिम", "कार्रवाई", "लागू"}, "reference": {"विषय", "संदर्भ", "टिप्पणी"}, "citation": {"स्रोत पहचान", "संस्था", "संदर्भ", "URL", "सीमा", "स्थिति"}, "provenance": {"रेसिपी पहचान", "स्रोत और संस्करण"}},
	}
	if localized := labels[language]; localized != nil {
		return localized[kind]
	}
	return labels["en"][kind]
}

func readerRecordTable(kind string, headers []string, rows [][]string, references ...map[int][]bookdocx.RecipeOccurrence) string {
	var out strings.Builder
	var occurrences map[int][]bookdocx.RecipeOccurrence
	if len(references) > 0 {
		occurrences = references[0]
	}
	if kind == "citation" {
		for rowIndex, row := range rows {
			out.WriteString(readerDetailedRecord(headers, row, tableRecipeOccurrences(occurrences, rowIndex)))
		}
		return out.String()
	}
	open := false
	for rowIndex, row := range rows {
		characters := 0
		longCell := false
		for _, cell := range row {
			characters += utf8.RuneCountInString(cell)
			longCell = longCell || utf8.RuneCountInString(cell) > 280 || strings.Count(cell, "\n") > 5
		}
		// A page-tall record needs its own repeated identity and full-width values.
		if characters > 900 || longCell {
			if open {
				out.WriteString("</tbody></table>")
				open = false
			}
			out.WriteString(readerDetailedRecord(headers, row, tableRecipeOccurrences(occurrences, rowIndex)))
			continue
		}
		if !open {
			fmt.Fprintf(&out, `<table class="reader-compact reader-%s"><thead><tr>`, kind)
			for _, header := range headers {
				fmt.Fprintf(&out, `<th scope="col">%s</th>`, html.EscapeString(header))
			}
			out.WriteString("</tr></thead><tbody>")
			open = true
		}
		out.WriteString("<tr>")
		for i, cell := range row {
			if i == 0 {
				fmt.Fprintf(&out, `<th scope="row">%s%s</th>`, html.EscapeString(cell), tableRecipeOccurrences(occurrences, rowIndex))
			} else {
				fmt.Fprintf(&out, "<td>%s</td>", html.EscapeString(cell))
			}
		}
		out.WriteString("</tr>")
	}
	if open {
		out.WriteString("</tbody></table>")
	}
	return out.String()
}

func readerDetailedRecord(headers, row []string, references ...string) string {
	var out strings.Builder
	identity := html.EscapeString(headers[0]) + ": " + html.EscapeString(row[0])
	marker := ""
	if len(references) > 0 {
		marker = references[0]
	}
	open := false
	for i := 1; i < len(row); i++ {
		if strings.TrimSpace(row[i]) == "" {
			continue
		}
		if readerLongField(row[i]) {
			if open {
				out.WriteString("</tbody></table>")
				open = false
			}
			// A split body row cannot repeat its row label; the field needs its own header.
			fmt.Fprintf(&out, `<table class="reader-compact reader-field-value"><thead><tr><th scope="col">%s%s</th></tr><tr><th scope="col">%s</th></tr></thead><tbody><tr class="reader-long-field"><td>%s</td></tr></tbody></table>`, identity, marker, html.EscapeString(headers[i]), html.EscapeString(row[i]))
			marker = ""
			continue
		}
		if !open {
			fmt.Fprintf(&out, `<table class="reader-compact reader-details"><colgroup><col style="width:24%%"><col style="width:76%%"></colgroup><thead><tr><th colspan="2" scope="colgroup">%s%s</th></tr></thead><tbody>`, identity, marker)
			marker = ""
			open = true
		}
		fmt.Fprintf(&out, `<tr><th scope="row">%s</th><td>%s</td></tr>`, html.EscapeString(headers[i]), html.EscapeString(row[i]))
	}
	if open {
		out.WriteString("</tbody></table>")
	}
	if out.Len() == 0 && strings.TrimSpace(row[0]) != "" {
		return readerFieldTable(bookdocx.Table{KeyValue: true, Rows: [][]string{{headers[0], row[0]}}}, "") + marker
	}
	return out.String()
}

func readerLongField(text string) bool {
	return utf8.RuneCountInString(text) > 900 || strings.Count(text, "\n") > 12
}

func readerProvenance(out *strings.Builder, blocks []bookdocx.Block, context readerBlockContext) bool {
	type record struct {
		id     string
		blocks []bookdocx.Block
	}
	var records []record
	for _, block := range blocks {
		text := ""
		if block.Paragraph != nil {
			for _, run := range block.Paragraph.Runs {
				text += run.Text
			}
		}
		if context.recipes[text] || block.Role == "provenance-heading" {
			records = append(records, record{id: text})
			continue
		}
		if len(records) == 0 || block.Image != nil || (block.Paragraph == nil && block.Table == nil) {
			return false
		}
		records[len(records)-1].blocks = append(records[len(records)-1].blocks, block)
	}
	if len(records) == 0 {
		return false
	}
	labels := readerRecordLabels(context.language, "provenance")
	for _, record := range records {
		var body strings.Builder
		fmt.Fprintf(&body, `<table class="reader-compact reader-provenance"><thead><tr><th>%s: %s</th></tr></thead><tbody>`, html.EscapeString(labels[0]), html.EscapeString(record.id))
		for i := 0; i < len(record.blocks); i++ {
			block := record.blocks[i]
			if block.Role == "signoff-heading" {
				readerRow(&body, readerSignoff(*block.Paragraph, *record.blocks[i+1].Table))
				i++
				continue
			}
			class := ""
			if block.Paragraph != nil {
				var text strings.Builder
				for _, run := range block.Paragraph.Runs {
					text.WriteString(run.Text)
				}
				if readerLongField(text.String()) {
					class = ` class="reader-long-field"`
				}
			}
			body.WriteString("<tr" + class + "><td>")
			if block.Paragraph != nil {
				body.WriteString("<p>" + readerRuns(*block.Paragraph) + "</p>")
			}
			if block.Table != nil {
				body.WriteString(readerTable(*block.Table))
			}
			body.WriteString("</td></tr>")
		}
		body.WriteString("</tbody></table>")
		readerRow(out, body.String())
	}
	return true
}

func readerTable(t bookdocx.Table) string {
	if t.KeyValue {
		return readerFieldTable(t, "")
	}
	if t.Writable && t.Header {
		return readerWritingTable(t)
	}
	var out strings.Builder
	stacked := false
	for _, row := range t.Rows {
		if len(row) > 2 {
			if len(row) > 3 {
				stacked = true
			}
			for _, cell := range row {
				if utf8.RuneCountInString(cell) > 64 {
					stacked = true
				}
			}
		}
	}
	if stacked && !t.Writable {
		if t.Header {
			for rowIndex, row := range t.Rows[1:] {
				out.WriteString(readerDetailedRecord(t.Rows[0], row, tableRecipeOccurrences(t.RecipeOccurrences, rowIndex+1)))
			}
			return out.String()
		}
		out.WriteString(`<div class="reader-records">`)
		for i, row := range t.Rows {
			class := "reader-record"
			characters := 0
			for _, cell := range row {
				characters += utf8.RuneCountInString(cell)
			}
			if len(row) <= 6 && characters <= 300 {
				class += " reader-short-record"
			}
			fmt.Fprintf(&out, `<div class="%s">`, class)
			for j, cell := range row {
				if i > 0 && t.Header {
					out.WriteString(`<p class="reader-label">` + html.EscapeString(t.Rows[0][j]) + `</p>`)
				}
				marker := ""
				if j == 0 {
					marker = tableRecipeOccurrences(t.RecipeOccurrences, i)
				}
				out.WriteString("<p>" + html.EscapeString(cell) + marker + "</p>")
			}
			out.WriteString("</div>")
		}
		out.WriteString("</div>")
	} else {
		class := "reader-data"
		if t.Writable {
			class += " reader-writing"
		}
		out.WriteString(`<table class="` + class + `">`)
		for i, row := range t.Rows {
			if i == 0 {
				if t.Header {
					out.WriteString("<thead>")
				} else {
					out.WriteString("<tbody>")
				}
			}
			out.WriteString("<tr>")
			tag := "td"
			if i == 0 && t.Header {
				tag = "th"
			}
			for column, cell := range row {
				content := html.EscapeString(cell)
				if t.Writable && cell == "" && tag == "td" {
					content = `<span class="write-line"></span>`
				}
				if column == 0 {
					content += tableRecipeOccurrences(t.RecipeOccurrences, i)
				}
				if tag == "th" {
					fmt.Fprintf(&out, `<th scope="col">%s</th>`, content)
				} else {
					fmt.Fprintf(&out, "<td>%s</td>", content)
				}
			}
			out.WriteString("</tr>")
			if i == 0 && t.Header {
				out.WriteString("</thead><tbody>")
			}
		}
		out.WriteString("</tbody></table>")
	}
	return out.String()
}

func readerWritingTable(t bookdocx.Table, headings ...bookdocx.Paragraph) string {
	var out strings.Builder
	var short [][]string
	var shortIndices []int
	flush := func() {
		if len(short) == 0 {
			return
		}
		class := "reader-data reader-writing"
		if len(t.Widths) > 0 {
			class += " reader-sized-writing"
		}
		if len(t.Rows[0]) == 3 && t.Rows[0][0] == "Row" && t.Rows[0][1] == "Field" && t.Rows[0][2] == "Recorded value" {
			class += " reader-wide-form"
		}
		fmt.Fprintf(&out, `<table class="%s">`, class)
		if len(t.Widths) > 0 {
			out.WriteString(`<colgroup>`)
			for _, width := range t.Widths {
				fmt.Fprintf(&out, `<col style="width:%d%%">`, width)
			}
			out.WriteString(`</colgroup>`)
		}
		out.WriteString(`<thead>`)
		for _, heading := range headings {
			fmt.Fprintf(&out, `<tr><th class="reader-writing-heading" colspan="%d" scope="colgroup">%s</th></tr>`, len(t.Rows[0]), readerRuns(heading))
		}
		out.WriteString(`<tr>`)
		for _, label := range t.Rows[0] {
			fmt.Fprintf(&out, `<th scope="col">%s</th>`, html.EscapeString(label))
		}
		out.WriteString(`</tr></thead><tbody>`)
		for rowIndex, row := range short {
			out.WriteString(`<tr>`)
			for column, value := range row {
				marker := ""
				if column == 0 {
					marker = tableRecipeOccurrences(t.RecipeOccurrences, shortIndices[rowIndex])
				}
				fmt.Fprintf(&out, `<td>%s%s</td>`, readerWritingValue(value), marker)
			}
			out.WriteString(`</tr>`)
		}
		out.WriteString(`</tbody></table>`)
		short = nil
		shortIndices = nil
	}
	for i, row := range t.Rows[1:] {
		long := false
		for _, value := range row {
			long = long || readerLongField(value)
		}
		if !long {
			short = append(short, row)
			shortIndices = append(shortIndices, i+1)
			continue
		}
		flush()
		identity := fmt.Sprintf("%d", i+1)
		if row[0] != "" && !readerLongField(row[0]) {
			identity += ". " + row[0]
		}
		for j, value := range row {
			out.WriteString(`<table class="reader-compact reader-writing reader-field-value"><thead>`)
			for _, heading := range headings {
				out.WriteString(`<tr><th class="reader-writing-heading" scope="col">` + readerRuns(heading) + `</th></tr>`)
			}
			marker := ""
			if j == 0 {
				marker = tableRecipeOccurrences(t.RecipeOccurrences, i+1)
			}
			fmt.Fprintf(&out, `<tr><th>%s%s</th></tr><tr><th scope="col">%s</th></tr></thead><tbody><tr class="reader-long-field"><td>%s</td></tr></tbody></table>`, html.EscapeString(identity), marker, html.EscapeString(t.Rows[0][j]), readerWritingValue(value))
		}
	}
	flush()
	return out.String()
}

func readerWritingValue(value string) string {
	if value == "" {
		return `<span class="write-line"></span>`
	}
	return html.EscapeString(value)
}
