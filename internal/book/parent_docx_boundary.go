package book

import (
	"crypto/sha256"
	"fmt"

	"github.com/madamgy/recipie/internal/bookdocx"
)

type ReaderDOCXAvailability string

const (
	ReaderDOCXAvailable                   ReaderDOCXAvailability = "available"
	ReaderDOCXUnavailableParentProjection ReaderDOCXAvailability = "unavailable_parent_projection"
)

func applyReaderDOCXBoundary(content *bookdocx.ReaderDocument) (ReaderDOCXAvailability, string, int, error) {
	if content == nil || len(content.DOCX) == 0 || len(content.DOCX) > bookdocx.MaxDOCXBytes {
		return "", "", 0, fmt.Errorf("reader source DOCX unavailable")
	}
	if content.Book != 1 && content.Book != 2 {
		return "", "", 0, fmt.Errorf("reader DOCX book is unknown")
	}
	length := len(content.DOCX)
	sourceHash := fmt.Sprintf("%x", sha256.Sum256(content.DOCX))
	if content.Book == 1 {
		content.DOCX = nil
		return ReaderDOCXUnavailableParentProjection, sourceHash, length, nil
	}
	return ReaderDOCXAvailable, sourceHash, length, nil
}
