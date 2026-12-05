package bookdocx

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"

	"github.com/madamgy/recipie/internal/bookmasters"
)

// ContentsPart identifies a part by its validated master slots, never by title matching.
type ContentsPart struct {
	RowSlot     string
	HeadingSlot string
	Title       string
	Purpose     string
	Modules     []string
}

func MasterContents(book int, language, version string) ([]ContentsPart, error) {
	m, err := Bindings(book, language, version)
	if err != nil {
		return nil, err
	}
	master, meta, err := bookmasters.Read(book, language, version)
	if err != nil {
		return nil, err
	}
	if version != "v1" || meta.SHA256 != m.SHA256 {
		return nil, fmt.Errorf("contents master manifest mismatch")
	}
	z, err := zip.NewReader(bytes.NewReader(master), int64(len(master)))
	if err != nil {
		return nil, err
	}
	f, err := z.Open("word/document.xml")
	if err != nil {
		return nil, err
	}
	data, readErr := io.ReadAll(io.LimitReader(f, MaxDOCXBytes+1))
	closeErr := f.Close()
	if readErr != nil {
		return nil, readErr
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if len(data) > MaxDOCXBytes {
		return nil, fmt.Errorf("contents master body exceeds size limit")
	}
	if _, err := locate(data, m); err != nil {
		return nil, err
	}
	root, err := parseXML(data)
	if err != nil {
		return nil, err
	}
	body := root.direct("document")[0].direct("body")[0]
	rows := body.direct("tbl")[0].direct("tr")
	prefix := fmt.Sprintf("master/book%d/%s/%s/", book, language, version)
	parts := make([]ContentsPart, len(rows)-1)
	for i, row := range rows[1:] {
		cells := row.direct("tc")
		if len(cells) != 3 || cells[1].words() == "" || cells[2].words() == "" {
			return nil, fmt.Errorf("contents source row %d is incomplete", i+2)
		}
		parts[i] = ContentsPart{RowSlot: fmt.Sprintf("%st1/r%d", prefix, i+2), Title: cells[1].words(), Purpose: cells[2].words()}
	}
	paragraph, table, heading := 0, 0, ""
	for _, child := range body.children {
		if child.is("p") {
			paragraph++
			if readerParagraph(child).Style == "Heading1" {
				heading = fmt.Sprintf("%sp%d", prefix, paragraph)
			}
		}
		if child.is("tbl") {
			table++
			if table >= 2 && table <= len(parts)+1 {
				if heading == "" || table > 2 && parts[table-3].HeadingSlot == heading {
					return nil, fmt.Errorf("contents part %d has no unique heading", table-1)
				}
				parts[table-2].HeadingSlot = heading
			}
		}
	}
	for _, binding := range m.Bindings {
		if binding.Table < 2 || binding.Table > len(parts)+1 {
			return nil, fmt.Errorf("contents module %s has no part", binding.Code)
		}
		part := &parts[binding.Table-2]
		part.Modules = append(part.Modules, binding.Code)
	}
	for _, part := range parts {
		if part.HeadingSlot == "" || len(part.Modules) == 0 {
			return nil, fmt.Errorf("contents part at %s is incomplete", part.RowSlot)
		}
	}
	return parts, nil
}
