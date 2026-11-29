package book

import (
	"bytes"
	"context"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/bookmasters"
	"github.com/madamgy/recipie/internal/models"
)

func TestBook1SourceContract(t *testing.T) {
	for _, test := range []struct {
		name     string
		contract Book1SourceContract
		required bool
	}{
		{"default current", Book1SourceCurrent, true},
		{"explicit legacy", Book1SourceLegacyUnbound, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			required, err := book1FixedSourceRequired(ReaderOptions{Book1SourceContract: test.contract})
			if err != nil || required != test.required {
				t.Fatalf("required=%t, err=%v", required, err)
			}
		})
	}
	options := ReaderOptions{Book1SourceContract: Book1SourceContract(255), ExpectedBook: 1, ExpectedLanguage: "en"}
	var output bytes.Buffer
	if err := RenderReaderHTML(&output, bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 1}}, options); err == nil || output.Len() != 0 {
		t.Fatalf("unknown contract produced %d bytes, err=%v", output.Len(), err)
	}
	result, err := RenderReader(context.Background(), bookdocx.Request{Book: 1, Language: "en"}, options)
	if err == nil || len(result.PDF) != 0 || len(result.DOCX) != 0 || len(result.HTML) != 0 {
		t.Fatalf("unknown contract produced output, err=%v", err)
	}
	for _, test := range []struct {
		name     string
		book     int
		language string
		options  ReaderOptions
	}{
		{"missing expectation", 1, "en", ReaderOptions{}},
		{"changed book", 2, "en", ReaderOptions{ExpectedBook: 1, ExpectedLanguage: "en"}},
		{"changed language", 1, "bn", ReaderOptions{ExpectedBook: 1, ExpectedLanguage: "en"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var out bytes.Buffer
			doc := bookdocx.ReaderDocument{Document: bookdocx.Document{Book: test.book, Language: test.language}}
			if err := RenderReaderHTML(&out, doc, test.options); err == nil || out.Len() != 0 {
				t.Fatalf("identity mismatch produced %d bytes, err=%v", out.Len(), err)
			}
		})
	}
}

func TestRenderHTMLRejectsInjectedPlannerClaims(t *testing.T) {
	_, set := responsiveFixture(t)
	for _, contract := range []Book1SourceContract{Book1SourceCurrent, Book1SourceLegacyUnbound} {
		for _, section := range []Section{
			{BlockID: "B1-PLANNER-SOURCE-01"},
			{TemplateID: "B1-PLANNER-SOURCE-01"},
			{Planner: &plannerView{}},
		} {
			b := set.Book1
			b.Sections = append(append([]Section(nil), b.Sections...), section)
			var out bytes.Buffer
			if err := RenderHTMLWithBook1SourceContract(&out, Kind1, b.Metadata, b, contract); err == nil || out.Len() != 0 {
				t.Fatalf("injected planner claim produced %d bytes, err=%v", out.Len(), err)
			}
		}
	}
}

func TestRenderHTMLPlannerHoldAndLegacySelection(t *testing.T) {
	_, set := responsiveFixture(t)
	for _, contract := range []Book1SourceContract{Book1SourceCurrent, Book1SourceLegacyUnbound} {
		b := set.Book1
		b.RecipeHold = &models.RecipeHold{Message: models.SwallowingReviewMessage}
		b.Sections = append(append([]Section(nil), b.Sections...), Section{BlockID: "B1-032"})
		var out bytes.Buffer
		if err := RenderHTMLWithBook1SourceContract(&out, Kind1, b.Metadata, b, contract); err == nil || out.Len() != 0 {
			t.Fatalf("held unscoped planner produced %d bytes, err=%v", out.Len(), err)
		}
	}
	b := set.Book1
	b.PlannerRows = []string{"T108"}
	var out bytes.Buffer
	if err := RenderHTMLWithBook1SourceContract(&out, Kind1, b.Metadata, b, Book1SourceLegacyUnbound); err == nil || out.Len() != 0 {
		t.Fatalf("legacy planner selection produced %d bytes, err=%v", out.Len(), err)
	}
}

func TestReaderRequiresPinnedBook1Master(t *testing.T) {
	_, master, err := bookmasters.Read(1, "en", "v1")
	if err != nil {
		t.Fatal(err)
	}
	options := ReaderOptions{Book1: &Book1{Metadata: Metadata{Language: "en"}}, ExpectedBook: 1, ExpectedLanguage: "en"}
	valid := bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 1, Language: "en", Version: "v1", TemplateSHA256: master.SHA256}}
	if err := validateReaderMaster(valid, options); err != nil {
		t.Fatalf("verified master rejected: %v", err)
	}
	for _, test := range []struct {
		name string
		edit func(*bookdocx.ReaderDocument)
	}{
		{"missing version", func(d *bookdocx.ReaderDocument) { d.Version = "" }},
		{"changed version", func(d *bookdocx.ReaderDocument) { d.Version = "v2" }},
		{"missing hash", func(d *bookdocx.ReaderDocument) { d.TemplateSHA256 = "" }},
		{"changed hash", func(d *bookdocx.ReaderDocument) { d.TemplateSHA256 = "changed" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			doc := valid
			test.edit(&doc)
			var out bytes.Buffer
			if err := RenderReaderHTML(&out, doc, options); err == nil || out.Len() != 0 {
				t.Fatalf("unverified master produced %d bytes, err=%v", out.Len(), err)
			}
		})
	}
	if err := validateReaderMaster(bookdocx.ReaderDocument{}, ReaderOptions{Book1SourceContract: Book1SourceLegacyUnbound}); err != nil {
		t.Fatalf("explicit older material rejected by master check: %v", err)
	}
}

func TestReaderRejectsMismatchedGenerationMetadata(t *testing.T) {
	if err := validateReaderContext(ReaderOptions{Book1: &Book1{}, ExpectedBook: 1}); err == nil {
		t.Fatal("empty generation language was accepted")
	}
	for _, test := range []struct {
		name    string
		book    int
		options ReaderOptions
	}{
		{"missing book one", 1, ReaderOptions{ExpectedBook: 1, ExpectedLanguage: "en"}},
		{"book one wrong language", 1, ReaderOptions{Book1: &Book1{Metadata: Metadata{Language: "bn"}}, ExpectedBook: 1, ExpectedLanguage: "en"}},
		{"missing book two", 2, ReaderOptions{ExpectedBook: 2, ExpectedLanguage: "en"}},
		{"book two wrong language", 2, ReaderOptions{Book2: &Book2{Metadata: Metadata{Language: "hi"}}, ExpectedBook: 2, ExpectedLanguage: "en"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			doc := bookdocx.ReaderDocument{Document: bookdocx.Document{Book: test.book, Language: "en"}}
			var out bytes.Buffer
			if err := RenderReaderHTML(&out, doc, test.options); err == nil || out.Len() != 0 {
				t.Fatalf("invalid generation metadata produced %d bytes, err=%v", out.Len(), err)
			}
			result, err := RenderReader(context.Background(), bookdocx.Request{Book: test.book, Language: "en"}, test.options)
			if err == nil || len(result.HTML) != 0 || len(result.PDF) != 0 || len(result.DOCX) != 0 || result.PreparedDocument != nil {
				t.Fatalf("invalid generation metadata produced reader output, err=%v", err)
			}
		})
	}
	for _, options := range []ReaderOptions{
		{Book1: &Book1{Metadata: Metadata{Language: "en"}}, ExpectedBook: 1, ExpectedLanguage: "en"},
		{Book2: &Book2{Metadata: Metadata{Language: "en"}}, ExpectedBook: 2, ExpectedLanguage: "en"},
		{Book1SourceContract: Book1SourceLegacyUnbound},
	} {
		if err := validateReaderContext(options); err != nil {
			t.Fatalf("valid generation context rejected: %v", err)
		}
	}
}

func TestRenderHTMLBook1SourceContract(t *testing.T) {
	_, set := responsiveFixture(t)
	var old bytes.Buffer
	if err := RenderHTMLWithBook1SourceContract(&old, Kind1, set.Book1.Metadata, set.Book1, Book1SourceLegacyUnbound); err != nil || old.Len() == 0 {
		t.Fatalf("explicit older Book 1 rejected: %v", err)
	}
	for _, test := range []struct {
		name     string
		meta     Metadata
		data     any
		contract Book1SourceContract
	}{
		{"unknown contract", set.Book1.Metadata, set.Book1, Book1SourceContract(255)},
		{"missing book", set.Book1.Metadata, (*Book1)(nil), Book1SourceCurrent},
		{"wrong type", set.Book1.Metadata, struct{}{}, Book1SourceCurrent},
		{"language mismatch", Metadata{Language: "bn"}, set.Book1, Book1SourceCurrent},
	} {
		t.Run(test.name, func(t *testing.T) {
			var out bytes.Buffer
			if err := RenderHTMLWithBook1SourceContract(&out, Kind1, test.meta, test.data, test.contract); err == nil || out.Len() != 0 {
				t.Fatalf("invalid Book 1 context produced %d bytes, err=%v", out.Len(), err)
			}
		})
	}
}

func TestReaderRequestIdentityBeforeOutput(t *testing.T) {
	for _, test := range []struct {
		name    string
		request bookdocx.Request
		options ReaderOptions
	}{
		{"book one missing expectation", bookdocx.Request{Book: 1, Language: "en"}, ReaderOptions{}},
		{"book two missing language", bookdocx.Request{Book: 2, Language: "en"}, ReaderOptions{ExpectedBook: 2}},
		{"book one changed to two", bookdocx.Request{Book: 2, Language: "en"}, ReaderOptions{ExpectedBook: 1, ExpectedLanguage: "en"}},
		{"book two changed to one", bookdocx.Request{Book: 1, Language: "en"}, ReaderOptions{ExpectedBook: 2, ExpectedLanguage: "en"}},
		{"book one changed language", bookdocx.Request{Book: 1, Language: "bn"}, ReaderOptions{ExpectedBook: 1, ExpectedLanguage: "en"}},
		{"book two changed language", bookdocx.Request{Book: 2, Language: "hi"}, ReaderOptions{ExpectedBook: 2, ExpectedLanguage: "en"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			result, err := RenderReader(context.Background(), test.request, test.options)
			if err == nil || len(result.PDF) != 0 || len(result.DOCX) != 0 || len(result.HTML) != 0 || result.PreparedDocument != nil {
				t.Fatalf("identity mismatch produced output, err=%v", err)
			}
		})
	}
}

func TestReaderIdentityContractModes(t *testing.T) {
	for _, test := range []struct {
		name     string
		book     int
		language string
		options  ReaderOptions
		valid    bool
	}{
		{"current book one", 1, "en", ReaderOptions{ExpectedBook: 1, ExpectedLanguage: "en"}, true},
		{"current book two", 2, "bn", ReaderOptions{ExpectedBook: 2, ExpectedLanguage: "bn"}, true},
		{"current invalid slot", 3, "en", ReaderOptions{ExpectedBook: 3, ExpectedLanguage: "en"}, false},
		{"explicit older material", 1, "en", ReaderOptions{Book1SourceContract: Book1SourceLegacyUnbound}, true},
		{"unknown mode", 1, "en", ReaderOptions{Book1SourceContract: Book1SourceContract(255), ExpectedBook: 1, ExpectedLanguage: "en"}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := validateReaderIdentity(test.book, test.language, test.options)
			if (err == nil) != test.valid {
				t.Fatalf("valid=%t, err=%v", test.valid, err)
			}
		})
	}
}
