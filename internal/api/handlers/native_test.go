package handlers

import (
	"bytes"
	"context"
	"encoding/base64"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/aidraft"
	"github.com/madamgy/recipie/internal/book"
	"github.com/madamgy/recipie/internal/bookdocx"
)

// Policy-route fixtures do not establish PDF pagination or rendered evidence.
func bindingFinalizer(_ context.Context, _ book.Set, prepared [2]book.ReaderResult, _ book.PairedReferenceExpectation, _ aidraft.Drafter) ([2]book.ReaderResult, []string, error) {
	return prepared, nil, nil
}

// Policy-route tests validate real content without printing every condition.
func bindingReader(ctx context.Context, request bookdocx.Request, options book.ReaderOptions) (book.ReaderResult, error) {
	raw, err := bookdocx.ReadContent(ctx, request)
	if err != nil {
		return book.ReaderResult{}, err
	}
	var html bytes.Buffer
	if err := book.RenderReaderHTML(&html, raw, options); err != nil {
		return book.ReaderResult{}, err
	}
	prepared, err := book.PrepareParentReader(raw, options)
	if err != nil {
		return book.ReaderResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return book.ReaderResult{}, err
	}
	sourceHash, sourceBytes := bytesSHA256(raw.DOCX), len(raw.DOCX)
	availability := book.ReaderDOCXAvailable
	if prepared.Book == 1 {
		prepared.DOCX = nil
		availability = book.ReaderDOCXUnavailableParentProjection
	}
	raw.DOCX = nil
	return book.ReaderResult{
		Result: bookdocx.Result{Document: prepared.Document, PDF: []byte("%PDF-1.4\n% route policy fixture\n%%EOF")},
		HTML:   html.Bytes(), LayoutVersion: book.ReaderLayoutVersion,
		RawDocument: &raw, PreparedDocument: &prepared,
		DOCXAvailability: availability, SourceDOCXSHA256: sourceHash, SourceDOCXBytes: sourceBytes,
	}, nil
}

func previewPDF(t *testing.T, doc string) []byte {
	t.Helper()
	_, encoded, ok := strings.Cut(doc, "data:application/pdf;base64,")
	if !ok {
		t.Fatal("native PDF preview missing")
	}
	encoded, _, _ = strings.Cut(encoded, `"`)
	pdf, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Fatalf("invalid preview PDF: %v", err)
	}
	return pdf
}

func pdfText(t *testing.T, pdf []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "book.pdf")
	if err := os.WriteFile(path, pdf, 0600); err != nil {
		t.Fatal(err)
	}
	text, err := exec.Command("pdftotext", "-layout", path, "-").CombinedOutput()
	if err != nil {
		t.Fatalf("PDF text extraction: %v: %s", err, text)
	}
	return string(text)
}

func pdfContainsPNG(t *testing.T, pdf []byte, encoded string) bool {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	want, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "book.pdf")
	if err := os.WriteFile(path, pdf, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, "pdfimages", "-list", path).CombinedOutput()
	if err != nil {
		t.Fatalf("PDF image inspection: %v: %s", err, output)
	}
	seen := map[string]bool{}
	for _, line := range strings.Split(string(output), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[0] == "page" || strings.HasPrefix(fields[0], "---") {
			continue
		}
		if len(fields) < 5 {
			t.Fatalf("invalid PDF image inventory row: %s", line)
		}
		page, pageErr := strconv.Atoi(fields[0])
		width, widthErr := strconv.Atoi(fields[3])
		height, heightErr := strconv.Atoi(fields[4])
		if pageErr != nil || widthErr != nil || heightErr != nil || page < 1 {
			t.Fatalf("invalid PDF image dimensions: %s", line)
		}
		if width != want.Bounds().Dx() || height != want.Bounds().Dy() || seen[fields[0]] {
			continue
		}
		seen[fields[0]] = true
		// Repeated page artwork need not be decoded to compare an exact upload.
		prefix := filepath.Join(dir, "image-page"+fields[0])
		output, err = exec.CommandContext(ctx, "pdfimages", "-f", fields[0], "-l", fields[0], "-png", path, prefix).CombinedOutput()
		if err != nil {
			t.Fatalf("PDF image page inspection: %v: %s", err, output)
		}
	}
	files, err := filepath.Glob(filepath.Join(dir, "image-*.png"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		got, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if got.Bounds() != want.Bounds() {
			continue
		}
		equal := true
		for y := want.Bounds().Min.Y; y < want.Bounds().Max.Y && equal; y++ {
			for x := want.Bounds().Min.X; x < want.Bounds().Max.X; x++ {
				wr, wg, wb, wa := want.At(x, y).RGBA()
				gr, gg, gb, ga := got.At(x, y).RGBA()
				if wr != gr || wg != gg || wb != gb || wa != ga {
					equal = false
					break
				}
			}
		}
		if equal {
			return true
		}
	}
	return false
}
