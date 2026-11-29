package handlers

import (
	"fmt"

	"github.com/madamgy/recipie/internal/book"
	"github.com/madamgy/recipie/internal/bookdocx"
)

func preparedSleepAudit(document *bookdocx.ReaderDocument, options book.ReaderOptions) (*book.SleepSourceAudit, error) {
	if document == nil {
		return nil, fmt.Errorf("sleep source has no observed prepared document")
	}
	audit, err := book.PreparedSleepSource(*document, options)
	if err != nil {
		return nil, fmt.Errorf("sleep source audit: %w", err)
	}
	return &audit, nil
}
