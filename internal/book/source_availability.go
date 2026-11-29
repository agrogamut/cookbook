package book

import "fmt"

func ValidateBook1SourceLanguage(language string) error {
	if language != "en" {
		return fmt.Errorf("Book 1 oral care forms source is unavailable in %q: no verified translation is available", language)
	}
	return nil
}

func ValidateBook1SourceProfileLanguage(languageID string) error {
	return ValidateBook1SourceLanguage(bookLanguage(languageID))
}
