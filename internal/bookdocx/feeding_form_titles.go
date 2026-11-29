package bookdocx

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"

	"github.com/madamgy/recipie/internal/bookmasters"
)

func FixedMealtimeMasterTitles(language, version string) (map[string][]ReaderParagraph, error) {
	manifest, err := Bindings(1, language, version)
	if err != nil {
		return nil, err
	}
	master, meta, err := bookmasters.Read(1, language, version)
	if err != nil {
		return nil, err
	}
	if meta.SHA256 != manifest.SHA256 {
		return nil, fmt.Errorf("fixed mealtime title master hash mismatch")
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
		return nil, fmt.Errorf("fixed mealtime title master exceeds size limit")
	}
	if _, err := locate(data, manifest); err != nil {
		return nil, err
	}
	root, err := parseXML(data)
	if err != nil {
		return nil, err
	}
	tables := root.direct("document")[0].direct("body")[0].direct("tbl")
	titles := make(map[string][]ReaderParagraph, 2)
	for _, binding := range manifest.Bindings {
		if binding.Code != "B1-29" && binding.Code != "B1-30" {
			continue
		}
		row := tables[binding.Table-1].direct("tr")[binding.Row-1]
		titles[binding.Code] = readerCell(row.direct("tc")[1])
	}
	if len(titles) != 2 {
		return nil, fmt.Errorf("fixed mealtime title bindings missing")
	}
	return titles, nil
}
