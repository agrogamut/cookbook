package api

import (
	"fmt"
	"os/exec"
	"strings"
	"testing"
)

func nativeSignoffPagePairs(text string, roles []string) error {
	pages := strings.Split(text, "\f")
	for _, role := range roles {
		found := 0
		for p, page := range pages {
			lines := strings.Split(page, "\n")
			for i, line := range lines {
				if strings.TrimSpace(line) != role {
					continue
				}
				found++
				rest := strings.Join(strings.Fields(strings.Join(lines[i+1:], "\n")), "")
				if !strings.HasPrefix(rest, "PrintednameSignatureDate") {
					return fmt.Errorf("page %d: %s separated from signature row", p+1, role)
				}
			}
		}
		if found != 1 {
			return fmt.Errorf("role %s occurs %d times", role, found)
		}
	}
	return nil
}

func assertNativeSignoffPagePairs(t *testing.T, path string) {
	t.Helper()
	text, err := exec.Command("pdftotext", "-raw", path, "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	if err := nativeSignoffPagePairs(string(text), []string{"Author", "Pediatrician", "Dietician", "Editor & co-author"}); err != nil {
		t.Fatal(err)
	}
}

func TestNativeSignoffPagePairOracle(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		valid      bool
	}{
		{"same-page", "Author\nPrinted name\nSignature\nDate\nRecorded name\n", true},
		{"blank-name", "Author\nPrinted name\nSignature\nDate\n", true},
		{"split-page", "Author\fPrinted name\nSignature\nDate\n", false},
		{"borrowed-row", "Author\nOther role\nPrinted name\nSignature\nDate\n", false},
		{"missing-label", "Printed name\nSignature\nDate\n", false},
		{"duplicate-label", "Author\nPrinted name\nSignature\nDate\nAuthor\nPrinted name\nSignature\nDate\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := nativeSignoffPagePairs(tc.text, []string{"Author"}); (err == nil) != tc.valid {
				t.Fatalf("oracle outcome: %v", err)
			}
		})
	}
}
