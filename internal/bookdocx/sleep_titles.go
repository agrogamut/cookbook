package bookdocx

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"

	"github.com/madamgy/recipie/internal/bookmasters"
)

func ModuleTitleParagraphs(book int, language, version string) (map[string][]ReaderParagraph, error) {
	manifest, err := Bindings(book, language, version)
	if err != nil {
		return nil, err
	}
	master, meta, err := bookmasters.Read(book, language, version)
	if err != nil {
		return nil, err
	}
	if meta.SHA256 != manifest.SHA256 {
		return nil, fmt.Errorf("title master manifest hash mismatch")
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
		return nil, fmt.Errorf("title master body exceeds size limit")
	}
	if _, err := locate(data, manifest); err != nil {
		return nil, err
	}
	root, err := parseXML(data)
	if err != nil {
		return nil, err
	}
	tables := root.direct("document")[0].direct("body")[0].direct("tbl")
	titles := make(map[string][]ReaderParagraph, len(manifest.Bindings))
	for _, binding := range manifest.Bindings {
		row := tables[binding.Table-1].direct("tr")[binding.Row-1]
		titles[binding.Code] = readerCell(row.direct("tc")[1])
	}
	return titles, nil
}
