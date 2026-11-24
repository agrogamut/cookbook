package bookdocx

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"

	"github.com/madamgy/recipie/internal/bookmasters"
)

// ModuleTitles reads title cells only after checking the master and binding hashes.
func ModuleTitles(book int, language, version string) (map[string]string, error) {
	m, err := Bindings(book, language, version)
	if err != nil {
		return nil, err
	}
	master, meta, err := bookmasters.Read(book, language, version)
	if err != nil {
		return nil, err
	}
	if meta.SHA256 != m.SHA256 {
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
	if _, err := locate(data, m); err != nil {
		return nil, err
	}
	root, err := parseXML(data)
	if err != nil {
		return nil, err
	}
	tables := root.direct("document")[0].direct("body")[0].direct("tbl")
	titles := make(map[string]string, len(m.Bindings))
	for _, binding := range m.Bindings {
		row := tables[binding.Table-1].direct("tr")[binding.Row-1]
		titles[binding.Code] = row.direct("tc")[1].words()
	}
	return titles, nil
}
