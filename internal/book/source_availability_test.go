package book

import (
	"strings"
	"testing"
)

func TestBook1SourceLanguageAvailability(t *testing.T) {
	if err := ValidateBook1SourceLanguage("en"); err != nil {
		t.Fatalf("English source rejected: %v", err)
	}
	for _, language := range []string{"bn", "hi", ""} {
		if err := ValidateBook1SourceLanguage(language); err == nil || !strings.Contains(err.Error(), "oral care forms") || !strings.Contains(err.Error(), "verified translation") {
			t.Fatalf("language %q did not report the missing source: %v", language, err)
		}
	}
}

func TestBook1SourceProfileLanguageAvailability(t *testing.T) {
	for _, language := range []string{"", "en", "English"} {
		if err := ValidateBook1SourceProfileLanguage(language); err != nil {
			t.Fatalf("profile language %q rejected: %v", language, err)
		}
	}
	for _, language := range []string{"bn", "Bangla", " Bengali ", "hi", "Hindi"} {
		if err := ValidateBook1SourceProfileLanguage(language); err == nil || !strings.Contains(err.Error(), "oral care forms") {
			t.Fatalf("profile language %q did not report the missing source: %v", language, err)
		}
	}
}
