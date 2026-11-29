package bookdocx

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"strings"
)

const toiletTitleMaster = "04ac1c951c0600fc77918a761b39314281822f08e889e96dcaa0ece333376dc7"

func projectToiletMedicalTitle(doc Document, constipation, bedWetting bool) (Document, error) {
	if doc.Book != 1 || doc.Language != "en" || doc.Version != "v1" || doc.TemplateSHA256 != toiletTitleMaster || len(doc.DOCX) == 0 || len(doc.DOCX) > MaxDOCXBytes || sha256.Sum256(doc.DOCX) != doc.digest || constipation == bedWetting {
		return Document{}, fmt.Errorf("medical title projection requires a verified single-topic Book 1 document")
	}
	zr, err := zip.NewReader(bytes.NewReader(doc.DOCX), int64(len(doc.DOCX)))
	if err != nil {
		return Document{}, fmt.Errorf("open medical title output: %w", err)
	}
	var output bytes.Buffer
	zw := zip.NewWriter(&output)
	found := false
	for _, f := range zr.File {
		if f.Name != "word/document.xml" {
			if err := zw.Copy(f); err != nil {
				return Document{}, fmt.Errorf("copy document part: %w", err)
			}
			continue
		}
		if found {
			return Document{}, fmt.Errorf("duplicate document part")
		}
		found = true
		r, err := f.Open()
		if err != nil {
			return Document{}, err
		}
		data, readErr := io.ReadAll(io.LimitReader(r, MaxDOCXBytes+1))
		closeErr := r.Close()
		if readErr != nil {
			return Document{}, readErr
		}
		if closeErr != nil {
			return Document{}, closeErr
		}
		if len(data) > MaxDOCXBytes {
			return Document{}, fmt.Errorf("oversized document part")
		}
		data, err = projectToiletTitleXML(data, constipation, bedWetting)
		if err != nil {
			return Document{}, err
		}
		h := f.FileHeader
		w, err := zw.CreateHeader(&h)
		if err != nil {
			return Document{}, err
		}
		if _, err := w.Write(data); err != nil {
			return Document{}, err
		}
	}
	if !found {
		return Document{}, fmt.Errorf("missing document part")
	}
	if err := zw.Close(); err != nil {
		return Document{}, err
	}
	if output.Len() > MaxDOCXBytes {
		return Document{}, fmt.Errorf("projected document exceeds size limit")
	}
	result := doc
	result.DOCX = output.Bytes()
	result.digest = sha256.Sum256(result.DOCX)
	return result, nil
}

func projectToiletTitleXML(data []byte, constipation, bedWetting bool) ([]byte, error) {
	root, err := parseXML(data)
	if err != nil {
		return nil, err
	}
	documents := root.direct("document")
	if len(documents) != 1 || len(documents[0].direct("body")) != 1 {
		return nil, fmt.Errorf("medical title body is missing")
	}
	var title *node
	for _, table := range documents[0].direct("body")[0].direct("tbl") {
		for _, row := range table.direct("tr") {
			cells := row.direct("tc")
			if len(cells) == 0 || cells[0].words() != "B1-40" {
				continue
			}
			if title != nil || len(cells) != 3 || cells[1].words() != "Constipation and bed-wetting" {
				return nil, fmt.Errorf("medical title anchor changed or duplicated")
			}
			text := cells[2].words()
			if !strings.Contains(text, "Main concern") || !strings.Contains(text, "Previous period of night-time dryness, if any") || strings.Contains(text, "Persistent constipation") != constipation || strings.Contains(text, "Return of bed-wetting") != bedWetting {
				return nil, fmt.Errorf("medical title source branches do not match")
			}
			title = cells[1]
		}
	}
	if title == nil {
		return nil, fmt.Errorf("medical title anchor missing")
	}
	label := "Constipation"
	if bedWetting {
		label = "Bed-wetting"
	}
	var edits []edit
	title.walk(func(n *node) {
		if !n.is("t") {
			return
		}
		value := ""
		if len(edits) == 0 {
			value = label
		}
		edits = append(edits, edit{n.openEnd, n.closeStart, []byte(escaped(value))})
	})
	if len(edits) == 0 {
		return nil, fmt.Errorf("medical title text is missing")
	}
	return splice(data, edits)
}
