package book

import (
	"fmt"
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
)

type parentBook2Text struct{ Source, Display string }

const parentBook2MasterSHA = "4cdb351dd8b51b3026f46c33660bbb5430e8176f8c091879c979b5e0b3d53731"

var parentBook2MasterText = map[string]parentBook2Text{
	"p47":          {"Purpose  Select beverages from the 400-beverage master according to eligibility.", ""},
	"t1/r8/c3/p1":  {"Select beverages from the 400-beverage master according to eligibility.", ""},
	"t12/r5/c1/p1": {"Final release date and version", "Final release date"},
	"t1/r9/c2/p1":  {"Recipe and beverage card standard", "Recipe and beverage details"},
	"t1/r9/c3/p1":  {"Keep every generated entry complete and internally consistent.", ""},
	"p49":          {"Part 8  Recipe and beverage card standard", "Part 8  Recipe and beverage details"},
	"p50":          {"Purpose  Keep every generated entry complete and internally consistent.", ""},
	"p57":          {"Book 2 parent FAQ framework", "Book 2 parent FAQ"},
	"p58":          {"The final personalized edition answers only questions relevant to the child profile. Answers must use approved parent-facing content and preserve medical review and emergency boundaries.", ""},
	"t11/r2/c2/p1": {"How should a recipe code be used with Book 1?", "How should a recipe be used with Book 1?"},
	"p71":          {"☐  Book 1 and Book 2 codes cross-validated", "☐  Book 1 and Book 2 references checked"},
	"p75":          {"☐  Version, date and evidence identifiers present", ""},
}

var parentBook2OtherMasters = map[string]struct {
	SHA   string
	Rules map[string]parentBook2Text
}{
	"bn": {"f51a2aceae03df027a8ca456e82de20bceb95cb14c7557dc7e9dc3cc5932603d", map[string]parentBook2Text{
		"p43":          {"উদ্দেশ্য  ৪০০-পানীয় মাস্টার থেকে যোগ্য পানীয় নির্বাচন।", ""},
		"p68":          {"☐  সংস্করণ তারিখ ও প্রমাণসূত্র শনাক্তকারী", ""},
		"t1/r8/c3/p1":  {"৪০০-পানীয় মাস্টার থেকে যোগ্য পানীয় নির্বাচন।", ""},
		"t12/r6/c1/p1": {"চূড়ান্ত প্রকাশ সংস্করণ", ""},
	}},
	"hi": {"12a7ea7cde8c032d8d2bb4a3dca45e93ed9c2b8652db84371d19521b7f672d38", map[string]parentBook2Text{
		"p43":          {"उद्देश्य  चार सौ पेयों के मुख्य संग्रह से पात्र पेयों का चयन करना।", ""},
		"p68":          {"☐  संस्करण तिथि और प्रमाण पहचान", ""},
		"t1/r8/c3/p1":  {"चार सौ पेयों के मुख्य संग्रह से पात्र पेयों का चयन करना।", ""},
		"t12/r6/c1/p1": {"अंतिम प्रकाशन और संस्करण", ""},
	}},
}

var parentBook2ModuleText = map[string][]parentBook2Text{
	"B2-06": {{"Source allergen tags are retained per recipe. No validated ingredient-substitution crosswalk was supplied.", "Allergen information is shown with each recipe. Ingredient substitutions have not been verified."}},
	"B2-43": {{"Each complete recipe entry in B2-09 through B2-14 carries its original ID, source, meal category, region and source review status. Immutable revision locators are in B2-56; B2-03 indexes exactly the same selected IDs.", "Each recipe includes its meal category, region and source review status."}},
	"B2-44": {{"Ingredient occurrence ordinals, raw source IDs, names and decimal gram quantities are printed once in each complete meal entry. B2-54 indexes those ingredients by the same recipe IDs. No household measures or cooked yields are inferred.", "Ingredient names and quantities in grams are shown with each recipe. Household measures and cooked yields have not been estimated."}},
	"B2-45": {{"The complete source preparation method and recorded preparation/cooking minutes appear in each meal entry. Steps are not shortened or replaced. Recipe IDs and meal locations are indexed in B2-03.", "The complete preparation method and recorded preparation and cooking times appear with each recipe."}},
	"B2-46": {{"Each meal entry includes recorded derived nutrition where available, with its formula, ingredient-mass basis and verified coverage. Source case estimates have no verified ingredient crosswalk and retain an explicit nutrition gap. No nutrient values are inferred from ingredient names.", "Calculated nutrition values are shown where available, together with the ingredient weight and verified coverage. Nutrition estimates from the supplied cases lack verified ingredient matches and are not presented as verified nutrition. Nutrient values are not estimated from ingredient names."}},
	"B2-47": {{"Source safety, age, diet, allergen, clinical and review fields are retained with each complete meal entry. Selection does not turn a source review flag into approval. Unsupported conditional prerequisites exclude affected source recipes before ranking; their precise gaps are reported with this generation.", "Safety, age, diet, allergen, clinical and review information appears with each recipe. Inclusion does not change the source review status. Required assessments and other prerequisites still apply."}},
}

func parentBook2ModuleProse(code, text string) string {
	for _, rule := range parentBook2ModuleText[code] {
		if text == rule.Source {
			return rule.Display
		}
	}
	category := map[string]string{
		"B2-16": "rice, cereal or millet", "B2-17": "dal, pulse or soy", "B2-18": "vegetable or fruit",
		"B2-19": "milk or milk alternative", "B2-20": "egg", "B2-21": "fish", "B2-22": "chicken or mutton",
	}[code]
	if category == "" {
		return text
	}
	if text == "Selected source ingredients have no verified "+category+" group crosswalk. Their original names and occurrence IDs remain in modules B2-44 and B2-54." {
		return "The selected ingredients have not been verified as belonging to the " + category + " group. Their names and quantities are shown with each recipe."
	}
	if text == "Source case ingredients have no verified food-group crosswalk and are not assigned to these groups by numeric ingredient suffix." {
		return "Ingredients without verified food-group information are not assigned to these groups."
	}
	return text
}

func prepareParentBook2Prose(doc *bookdocx.ReaderDocument) error {
	if doc.Book != 2 {
		return nil
	}
	rules, masterSHA := parentBook2MasterText, parentBook2MasterSHA
	if doc.Language != "en" {
		other, ok := parentBook2OtherMasters[doc.Language]
		if !ok {
			return nil
		}
		rules, masterSHA = other.Rules, other.SHA
	}
	cleanMaster := func(p *bookdocx.ReaderParagraph) error {
		key := strings.TrimPrefix(p.SourceSlot, "master/book2/"+doc.Language+"/v1/")
		rule, ok := rules[key]
		if !ok || key == p.SourceSlot {
			return nil
		}
		if doc.Version != "v1" || doc.TemplateSHA256 != masterSHA || parentBook2Runs(p.Runs) != rule.Source {
			return fmt.Errorf("parent Book 2 source changed at %s", p.SourceSlot)
		}
		parentBook2Replace(&p.Runs, rule.Display)
		return nil
	}
	// Fixed tables count preceding context nodes, including an emptied introduction.
	for _, node := range doc.Nodes {
		if p := node.Paragraph; p != nil {
			if err := cleanMaster(p); err != nil {
				return err
			}
		}
		if table := node.Table; table != nil {
			for ri := range table.Rows {
				for ci := range table.Rows[ri].Cells {
					for pi := range table.Rows[ri].Cells[ci] {
						if err := cleanMaster(&table.Rows[ri].Cells[ci][pi]); err != nil {
							return err
						}
					}
				}
			}
		}
		if m := node.Module; m != nil {
			m.Content.Gap = parentBook2ModuleProse(m.Code, m.Content.Gap)
			for i := range m.Content.Blocks {
				block := &m.Content.Blocks[i]
				if block.ProtectedNotice() || block.Source != "" || block.Role != "" || block.Table != nil || block.Image != nil || block.Paragraph == nil {
					continue
				}
				text := parentBook2Runs(block.Paragraph.Runs)
				if display := parentBook2ModuleProse(m.Code, text); display != text {
					parentBook2Replace(&block.Paragraph.Runs, display)
				}
			}
		}
	}
	return nil
}

func parentBook2Runs(runs []bookdocx.Run) string {
	var text strings.Builder
	for _, run := range runs {
		text.WriteString(run.Text)
	}
	return text.String()
}

func parentBook2Replace(runs *[]bookdocx.Run, text string) {
	if len(*runs) == 0 {
		*runs = []bookdocx.Run{{Text: text}}
		return
	}
	(*runs)[0].Text = text
	for i := 1; i < len(*runs); i++ {
		(*runs)[i].Text = ""
	}
}
