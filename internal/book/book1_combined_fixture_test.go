package book

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
)

func TestBook1CombinedFixture(t *testing.T) {
	path, output := os.Getenv("BOOK1_COMBINED_FIXTURE"), os.Getenv("BOOK1_COMBINED_OUTPUT")
	live := readerLiveRequested(t)
	if live {
		output = t.TempDir()
	}
	if (path == "" && !live) || output == "" {
		t.Skip("set BOOK1_COMBINED_FIXTURE and BOOK1_COMBINED_OUTPUT for private Book 1 verification")
	}
	if path != "" && live {
		t.Fatal("choose one reader fixture source")
	}
	var data []byte
	if !live {
		var err error
		data, err = os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(output, 0700); err != nil {
		t.Fatal(err)
	}
	defer ShutdownBrowser()
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("held-%t", held), func(t *testing.T) {
			var fixture struct {
				Stored profile.Stored
				Set    Set
			}
			var prepare func(*NativeSet)
			if live {
				stored, set, pool := readerLiveFixture(t)
				fixture.Stored, fixture.Set = stored, set
				prepare = func(n *NativeSet) { readerLiveBindings(t, pool, fixture.Set, n) }
			} else if err := json.Unmarshal(data, &fixture); err != nil {
				t.Fatal(err)
			}
			if fixture.Set.AsOf.IsZero() || len(fixture.Set.Book1.Sections) == 0 || len(fixture.Set.RecipeReferences) == 0 {
				t.Fatal("complete assembled source fixture required")
			}
			if held {
				// This is a controlled held projection of the retained assembly, not a new engine run.
				fixture.Stored.Conditions = []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes"}}
				fixture.Set = heldSet(fixture.Stored, fixture.Set)
			}
			before, err := json.Marshal(fixture)
			if err != nil {
				t.Fatal(err)
			}
			beforeLive := readerLiveState(fixture.Stored, fixture.Set)
			bindings := NativeBindings(fixture.Stored, fixture.Set)
			if err := NativePhotos(&bindings, fixture.Set); err != nil {
				t.Fatal(err)
			}
			if prepare != nil {
				prepare(&bindings)
			}
			request := bindings.Books[0]
			if held && (len(request.RecipeReferences) != 0 || len(fixture.Set.Book2.MealSections) != 0 || len(fixture.Set.RecipeReferences) != 0) {
				t.Fatal("held projection retained recipes or references")
			}
			if !held && len(request.RecipeReferences) != len(fixture.Set.RecipeReferences) {
				t.Fatal("ordinary Book 1 lost its paired references")
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			pair := bindings.PairedReferenceExpectation()
			result, err := RenderReader(ctx, request, ReaderOptions{Book1: &fixture.Set.Book1, Book2: &fixture.Set.Book2, ExpectedBook: 1, ExpectedLanguage: fixture.Set.Book1.Metadata.Language, ExpectedChildID: &fixture.Stored.ChildID, PairedReferences: &pair})
			cancel()
			if err != nil {
				t.Fatal(err)
			}
			name := fmt.Sprintf("book1-held-%t", held)
			for ext, content := range map[string][]byte{"pdf": result.PDF, "html": result.HTML} {
				if err := readerFixtureWrite(live, filepath.Join(output, name+"."+ext), content); err != nil {
					t.Fatal(err)
				}
			}
			var words []string
			for _, page := range pageBoxes(t, result.PDF) {
				for _, word := range page.Words {
					words = append(words, word.Text)
				}
			}
			text := strings.Join(words, " ")
			if held {
				for _, want := range []string{models.SwallowingReviewMessage, heldStageReferenceScope} {
					if !strings.Contains(text, want) {
						t.Errorf("held Book 1 lost %q", want)
					}
				}
				for _, bad := range []string{"Meal-wise feeding plan", "detailed recipe stays in Book 2", "are scored against", "the two books agree", "behind every recipe in this book"} {
					if strings.Contains(text, bad) {
						t.Errorf("held Book 1 retained %q", bad)
					}
				}
			} else if strings.Contains(text, heldStageReferenceScope) || strings.Contains(text, models.SwallowingReviewMessage) {
				t.Fatal("ordinary Book 1 acquired held context")
			}
			after, err := json.Marshal(fixture)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatal("Book 1 rendering changed the input model")
			}
			if live && beforeLive != readerLiveState(fixture.Stored, fixture.Set) {
				t.Fatal("Book 1 rendering changed in-memory source context")
			}
			if live {
				t.Logf("BOOK1_COMPONENT fresh in-process assembly held=%t input=%x pdf=%x html=%x", held, sha256.Sum256(before), sha256.Sum256(result.PDF), sha256.Sum256(result.HTML))
			} else {
				t.Logf("BOOK1_COMPONENT fixture=%x held=%t input=%x pdf=%x html=%x", sha256.Sum256(data), held, sha256.Sum256(before), sha256.Sum256(result.PDF), sha256.Sum256(result.HTML))
			}
		})
	}
}
