package book

import (
	"bytes"
	"context"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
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
