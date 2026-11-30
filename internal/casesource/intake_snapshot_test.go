package casesource

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var errIntakeSnapshotChanged = errors.New("intake snapshot differs")

const maxIntakeSnapshotBytes = 512 << 20

// Whole-intake JSON retains duplicate archive-sized buffers beside the parsed source.
func writeIntakeSnapshot(w io.Writer, intake *Intake) error {
	enc := json.NewEncoder(w)
	if intake == nil {
		return enc.Encode(intake)
	}
	metadata := *intake
	metadata.Archive, metadata.Baseline = nil, nil
	metadata.Locales, metadata.Glossary, metadata.Report.Findings = nil, nil, nil
	if err := enc.Encode(metadata); err != nil {
		return err
	}
	for _, archive := range []*Archive{intake.Archive, intake.Baseline} {
		if archive == nil {
			if err := enc.Encode(archive); err != nil {
				return err
			}
			continue
		}
		header := *archive
		header.Workbooks = nil
		if err := enc.Encode(header); err != nil {
			return err
		}
		if err := encodeSnapshotSlice(enc, "workbooks", archive.Workbooks, func(workbook Workbook) error {
			header := workbook
			header.Sheets = nil
			if err := enc.Encode(header); err != nil {
				return err
			}
			return encodeSnapshotSlice(enc, "sheets", workbook.Sheets, func(sheet Sheet) error {
				header := sheet
				header.Rows = nil
				if err := enc.Encode(header); err != nil {
					return err
				}
				return encodeSnapshotSlice(enc, "rows", sheet.Rows, nil)
			})
		}); err != nil {
			return err
		}
	}
	if err := encodeSnapshotSlice(enc, "locales", intake.Locales, nil); err != nil {
		return err
	}
	if err := encodeSnapshotSlice(enc, "glossary", intake.Glossary, nil); err != nil {
		return err
	}
	return encodeSnapshotSlice(enc, "findings", intake.Report.Findings, nil)
}

func encodeSnapshotSlice[T any](enc *json.Encoder, kind string, values []T, encode func(T) error) error {
	if err := enc.Encode(struct {
		Kind   string
		Nil    bool
		Length int
	}{kind, values == nil, len(values)}); err != nil {
		return err
	}
	for _, value := range values {
		var err error
		if encode == nil {
			err = enc.Encode(value)
		} else {
			err = encode(value)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func captureIntakeSnapshot(t *testing.T, intake *Intake) *os.File {
	t.Helper()
	f, err := os.Create(filepath.Join(t.TempDir(), "intake.snapshot"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := f.Close(); err != nil {
			t.Error(err)
		}
	})
	w := bufio.NewWriterSize(f, 32<<10)
	limit := &intakeSnapshotLimit{writer: w, remaining: maxIntakeSnapshotBytes}
	if err := writeIntakeSnapshot(limit, intake); err != nil {
		t.Fatal(err)
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	t.Logf("intake snapshot bytes=%d limit=%d", maxIntakeSnapshotBytes-limit.remaining, maxIntakeSnapshotBytes)
	return f
}

type intakeSnapshotLimit struct {
	writer    io.Writer
	remaining int
}

func (w *intakeSnapshotLimit) Write(p []byte) (int, error) {
	if len(p) > w.remaining {
		return 0, errors.New("intake snapshot exceeds temporary disk limit")
	}
	n, err := w.writer.Write(p)
	w.remaining -= n
	if err == nil && n != len(p) {
		err = io.ErrShortWrite
	}
	return n, err
}

func compareIntakeSnapshot(snapshot *os.File, intake *Intake) error {
	if _, err := snapshot.Seek(0, io.SeekStart); err != nil {
		return err
	}
	r := bufio.NewReaderSize(snapshot, 32<<10)
	if err := writeIntakeSnapshot(&intakeSnapshotComparison{source: r}, intake); err != nil {
		return err
	}
	if _, err := r.ReadByte(); err != io.EOF {
		if err != nil {
			return err
		}
		return fmt.Errorf("%w: unread snapshot suffix", errIntakeSnapshotChanged)
	}
	return nil
}

type intakeSnapshotComparison struct {
	source io.Reader
	buffer [32 << 10]byte
}

func (w *intakeSnapshotComparison) Write(p []byte) (int, error) {
	written := 0
	for len(p) != 0 {
		n := min(len(p), len(w.buffer))
		if _, err := io.ReadFull(w.source, w.buffer[:n]); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return written, fmt.Errorf("%w: snapshot ended", errIntakeSnapshotChanged)
			}
			return written, err
		}
		if !bytes.Equal(p[:n], w.buffer[:n]) {
			return written, errIntakeSnapshotChanged
		}
		written += n
		p = p[n:]
	}
	return written, nil
}

func intakeSnapshotFixture() *Intake {
	ingredient := Ingredient{Ordinal: 1, RawID: "source-id", RawName: "source-name", RawGrams: "1.00", Grams: "1"}
	archive := func(identity string) *Archive {
		return &Archive{SHA256: identity, Workbooks: []Workbook{{Name: identity + ".xlsx", SHA256: "member", Case: 1, Sheets: []Sheet{{Name: "source", Part: "sheet1.xml", Headers: []string{"first", "second"}, Rows: []Row{
			{Number: 4, RecipeID: "first", Cells: []Cell{{Ref: "A4", Type: "s", RawValue: "0", Value: "source text"}}, Ingredients: []Ingredient{ingredient}},
			{Number: 5, RecipeID: "second", Cells: []Cell{{Ref: "A5", Value: "other text"}}},
		}}}}}}
	}
	return &Intake{
		Archive: archive("current"), Baseline: archive("baseline"),
		Locales:  []LocaleRow{{Case: 1, Row: 4, MasterRow: 4, Ordinal: 1, RecipeID: "first", Field: "ingredient", English: "source-name", EnglishSHA256: "english", Bengali: "source translation", RawQuantity: "1.00", Note: "source note", Ingredient: &ingredient}},
		Glossary: []GlossaryRow{{Case: 1, Row: 2, English: "source-name", Site: "source site", Bengali: "source translation"}},
		Report: IntakeReport{
			ArchiveSHA256: "current", BaselineSHA256: "baseline", ParserVersion: "test", ActivationBlocked: true,
			Workbooks: 1, Recipes: 2, Audits: 2, Occurrences: 1, Translations: 1, Glossary: 1, ExpandedBytes: 123,
			FindingCounts: map[string]int{"a": 1, "b": 2}, FieldChanges: map[string]int{"field": 1}, AllergenRemovals: map[string]int{"record": 1},
			Findings: []Finding{{Code: "source-change", Case: 1, RecipeID: "first", Sheet: "source", Row: 4, Evidence: map[string]string{"before": "source text", "after": "other text"}}},
		},
	}
}

func TestIntakeSnapshotEquivalence(t *testing.T) {
	i := intakeSnapshotFixture()
	before, err := json.Marshal(i)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := captureIntakeSnapshot(t, i)
	if err := compareIntakeSnapshot(snapshot, i); err != nil {
		t.Fatal("unchanged intake rejected", err)
	}
	i.Report.FindingCounts = map[string]int{"b": 2, "a": 1}
	if err := compareIntakeSnapshot(snapshot, i); err != nil {
		t.Fatal("map insertion order changed equality", err)
	}
	after, err := json.Marshal(i)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("snapshot changed the input", err)
	}
	nilSnapshot := captureIntakeSnapshot(t, nil)
	if err := compareIntakeSnapshot(nilSnapshot, nil); err != nil {
		t.Fatal(err)
	}
	if err := compareIntakeSnapshot(nilSnapshot, &Intake{}); !errors.Is(err, errIntakeSnapshotChanged) {
		t.Fatal("nil intake equated with empty intake", err)
	}
}

func TestIntakeSnapshotRejectsMutation(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*Intake)
	}{
		{"archive identity", func(i *Intake) { i.Archive.SHA256 += "x" }},
		{"baseline identity", func(i *Intake) { i.Baseline.SHA256 += "x" }},
		{"archive removed", func(i *Intake) { i.Archive = nil }},
		{"archive order", func(i *Intake) { i.Archive, i.Baseline = i.Baseline, i.Archive }},
		{"workbook name", func(i *Intake) { i.Archive.Workbooks[0].Name += "x" }},
		{"workbook hash", func(i *Intake) { i.Baseline.Workbooks[0].SHA256 += "x" }},
		{"workbook case", func(i *Intake) { i.Archive.Workbooks[0].Case++ }},
		{"sheet name", func(i *Intake) { i.Archive.Workbooks[0].Sheets[0].Name += "x" }},
		{"sheet part", func(i *Intake) { i.Archive.Workbooks[0].Sheets[0].Part += "x" }},
		{"sheet header", func(i *Intake) { i.Archive.Workbooks[0].Sheets[0].Headers[0] += "x" }},
		{"row number", func(i *Intake) { i.Archive.Workbooks[0].Sheets[0].Rows[0].Number++ }},
		{"row recipe", func(i *Intake) { i.Archive.Workbooks[0].Sheets[0].Rows[0].RecipeID += "x" }},
		{"cell source", func(i *Intake) { i.Archive.Workbooks[0].Sheets[0].Rows[0].Cells[0].RawValue += "x" }},
		{"cell value", func(i *Intake) { i.Baseline.Workbooks[0].Sheets[0].Rows[0].Cells[0].Value += "x" }},
		{"cell identity", func(i *Intake) { i.Archive.Workbooks[0].Sheets[0].Rows[0].Cells[0].Ref = "B4" }},
		{"cell type", func(i *Intake) { i.Archive.Workbooks[0].Sheets[0].Rows[0].Cells[0].Type = "n" }},
		{"ingredient source", func(i *Intake) { i.Archive.Workbooks[0].Sheets[0].Rows[0].Ingredients[0].RawName += "x" }},
		{"ingredient quantity", func(i *Intake) { i.Baseline.Workbooks[0].Sheets[0].Rows[0].Ingredients[0].RawGrams += "0" }},
		{"row order", func(i *Intake) { r := i.Archive.Workbooks[0].Sheets[0].Rows; r[0], r[1] = r[1], r[0] }},
		{"row appended", func(i *Intake) { s := &i.Archive.Workbooks[0].Sheets[0]; s.Rows = append(s.Rows, s.Rows[0]) }},
		{"row removed", func(i *Intake) { s := &i.Archive.Workbooks[0].Sheets[0]; s.Rows = s.Rows[:1] }},
		{"locale text", func(i *Intake) { i.Locales[0].Bengali += "x" }},
		{"locale source", func(i *Intake) { i.Locales[0].EnglishSHA256 += "x" }},
		{"locale occurrence", func(i *Intake) { i.Locales[0].Ordinal++ }},
		{"locale ingredient", func(i *Intake) { i.Locales[0].Ingredient.Grams = "2" }},
		{"locale ingredient removed", func(i *Intake) { i.Locales[0].Ingredient = nil }},
		{"glossary site", func(i *Intake) { i.Glossary[0].Site += "x" }},
		{"glossary text", func(i *Intake) { i.Glossary[0].Bengali += "x" }},
		{"report identity", func(i *Intake) { i.Report.ArchiveSHA256 += "x" }},
		{"report gate", func(i *Intake) { i.Report.ActivationBlocked = false }},
		{"report count", func(i *Intake) { i.Report.Translations++ }},
		{"report findings count", func(i *Intake) { i.Report.FindingCounts["a"]++ }},
		{"report field change", func(i *Intake) { i.Report.FieldChanges["field"]++ }},
		{"report allergen removal", func(i *Intake) { i.Report.AllergenRemovals["record"]++ }},
		{"finding identity", func(i *Intake) { i.Report.Findings[0].Row++ }},
		{"finding evidence", func(i *Intake) { i.Report.Findings[0].Evidence["before"] += "x" }},
		{"finding removed", func(i *Intake) { i.Report.Findings = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			i := intakeSnapshotFixture()
			snapshot := captureIntakeSnapshot(t, i)
			tc.edit(i)
			if err := compareIntakeSnapshot(snapshot, i); !errors.Is(err, errIntakeSnapshotChanged) {
				t.Fatal("mutation was not detected", err)
			}
		})
	}
}

func TestIntakeSnapshotPreservesEmptyCollections(t *testing.T) {
	for _, tc := range []struct {
		name    string
		makeNil func(*Intake)
		empty   func(*Intake)
	}{
		{"workbooks", func(i *Intake) { i.Archive.Workbooks = nil }, func(i *Intake) { i.Archive.Workbooks = []Workbook{} }},
		{"sheets", func(i *Intake) { i.Archive.Workbooks[0].Sheets = nil }, func(i *Intake) { i.Archive.Workbooks[0].Sheets = []Sheet{} }},
		{"rows", func(i *Intake) { i.Archive.Workbooks[0].Sheets[0].Rows = nil }, func(i *Intake) { i.Archive.Workbooks[0].Sheets[0].Rows = []Row{} }},
		{"locales", func(i *Intake) { i.Locales = nil }, func(i *Intake) { i.Locales = []LocaleRow{} }},
		{"glossary", func(i *Intake) { i.Glossary = nil }, func(i *Intake) { i.Glossary = []GlossaryRow{} }},
		{"findings", func(i *Intake) { i.Report.Findings = nil }, func(i *Intake) { i.Report.Findings = []Finding{} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			i := intakeSnapshotFixture()
			tc.makeNil(i)
			snapshot := captureIntakeSnapshot(t, i)
			tc.empty(i)
			if err := compareIntakeSnapshot(snapshot, i); !errors.Is(err, errIntakeSnapshotChanged) {
				t.Fatal("nil collection equated with empty collection", err)
			}
		})
	}
}

type intakeSnapshotWriteSizes struct{ largest, total int }

func (w *intakeSnapshotWriteSizes) Write(p []byte) (int, error) {
	w.largest = max(w.largest, len(p))
	w.total += len(p)
	return len(p), nil
}

func TestIntakeSnapshotUsesBoundedRecords(t *testing.T) {
	i := intakeSnapshotFixture()
	row := i.Archive.Workbooks[0].Sheets[0].Rows[0]
	row.Cells[0].Value = strings.Repeat("source text", 128)
	for range 1024 {
		i.Archive.Workbooks[0].Sheets[0].Rows = append(i.Archive.Workbooks[0].Sheets[0].Rows, row)
	}
	var writes intakeSnapshotWriteSizes
	if err := writeIntakeSnapshot(&writes, i); err != nil {
		t.Fatal(err)
	}
	if writes.total < 1<<20 || writes.largest > 8<<10 {
		t.Fatalf("snapshot serialized a whole collection: total=%d largest=%d", writes.total, writes.largest)
	}
	snapshot := captureIntakeSnapshot(t, i)
	if err := compareIntakeSnapshot(snapshot, i); err != nil {
		t.Fatal(err)
	}
	if _, err := snapshot.Seek(0, io.SeekEnd); err != nil {
		t.Fatal(err)
	}
	if _, err := snapshot.WriteString("unexpected trailing bytes"); err != nil {
		t.Fatal(err)
	}
	if err := compareIntakeSnapshot(snapshot, i); !errors.Is(err, errIntakeSnapshotChanged) {
		t.Fatal("snapshot suffix was not checked", err)
	}
	if err := snapshot.Truncate(1); err != nil {
		t.Fatal(err)
	}
	if err := compareIntakeSnapshot(snapshot, i); !errors.Is(err, errIntakeSnapshotChanged) {
		t.Fatal("truncated snapshot was accepted", err)
	}
}

type intakeSnapshotIOError struct{ err error }

func (e intakeSnapshotIOError) Write([]byte) (int, error) { return 0, e.err }
func (e intakeSnapshotIOError) Read([]byte) (int, error)  { return 0, e.err }

func TestIntakeSnapshotIOErrors(t *testing.T) {
	want := errors.New("snapshot IO failure")
	if err := writeIntakeSnapshot(intakeSnapshotIOError{want}, intakeSnapshotFixture()); !errors.Is(err, want) {
		t.Fatal("write error lost", err)
	}
	comparison := &intakeSnapshotComparison{source: intakeSnapshotIOError{want}}
	if err := writeIntakeSnapshot(comparison, intakeSnapshotFixture()); !errors.Is(err, want) {
		t.Fatal("read error lost", err)
	}
	var output bytes.Buffer
	limit := &intakeSnapshotLimit{writer: &output, remaining: 3}
	if n, err := limit.Write([]byte("abc")); err != nil || n != 3 {
		t.Fatal(n, err)
	}
	if n, err := limit.Write([]byte("d")); err == nil || n != 0 || output.String() != "abc" {
		t.Fatal("disk limit did not stop the write", n, err)
	}
}
