package book

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/madamgy/recipie/internal/aidraft"
	"github.com/madamgy/recipie/internal/engine"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
)

// blockTemplate maps a Book 1 content block to the provider's template id from
// MadamGY_PDF_Template_Contract_V1.json. Hand-written, because the workbook carries no
// template column and guessing from a block's title would put clinical content in the wrong
// visual treatment -- B1-RED-01 is the high-contrast warning panel, and a red-flag block
// rendered as an ordinary table would lose exactly the emphasis it needs.
//
// A block with no entry is not rendered, and AssembleBook1 reports it.
//
// For most of this branch's life that was true of twenty-five of the thirty-two blocks, and
// the omission message said they had "no template mapping" -- accurate about the code and
// wrong about the data. The provider had declared each block's format in table_or_format, its
// columns in writable_fields and its monitoring axis in monitoring_fields, and had shipped
// the body content in four separate tables that nothing queried. Reading those columns as the
// page's layout is following the provider's declaration; it is not the invented layout this
// comment was written to forbid. What stays forbidden is unchanged: drafting the guidance
// prose those pages do not carry text for. See docs/book1-block-sources.md.
var blockTemplate = map[string]string{
	"B1-001": "B1-PROFILE-01",
	"B1-002": "B1-TRACKER-01",
	// B1-003 is the provider's "Writable monitoring table" of dated anthropometry, and its
	// declared inputs -- DOB, sex, weight, length/height, BMI and HC where age-appropriate --
	// are exactly what child_growth_measurement stores.
	//
	// B1-004 (growth trend interpretation) is deliberately NOT mapped alongside it, and is the
	// only block in the workbook that stays unmapped. Its declared input is a
	// "z-score/percentile engine", which this project does not have: interpreting a trend
	// means computing against the WHO reference tables, and a trend stated without them would
	// be a clinical finding with no source. It stays an omission.
	"B1-003": "B1-GROWTH-01",
	"B1-005": "B1-STAGE-01",
	"B1-006": "B1-STAGE-01",
	"B1-007": "B1-STAGE-01",
	"B1-008": "B1-STAGE-01",
	"B1-009": "B1-VAX-01",
	"B1-010": "B1-TRACKER-01",
	"B1-011": "B1-DEV-01",
	"B1-012": "B1-RED-01",
	"B1-013": "B1-TRACKER-01",
	"B1-014": "B1-DEV-01",
	"B1-015": "B1-ILLNESS-01",
	"B1-016": "B1-ILLNESS-01",
	"B1-017": "B1-TRACKER-01",
	"B1-018": "B1-SAFETY-01",
	"B1-019": "B1-TRACKER-01",
	"B1-020": "B1-TRACKER-01",
	"B1-021": "B1-TRACKER-01",
	"B1-022": "B1-REFS-01",
	"B1-023": "B1-DAILY-01",
	"B1-024": "B1-DAILY-01",
	"B1-025": "B1-DAILY-01",
	"B1-026": "B1-DAILY-01",
	"B1-027": "B1-DAILY-01",
	"B1-028": "B1-DAILY-01",
	"B1-029": "B1-DAILY-01",
	"B1-030": "B1-DAILY-01",
	"B1-031": "B1-TRACKER-01",
	"B1-032": "B1-DAILY-01",
}

// doctorApproachEligible names the blocks that reach the page today with no red-flag or
// doctor-approach content of their own -- verified live against the rendered book, not against
// gap_register's stated "27", which does not reconcile against current code and predates the
// block-source mapping. Every other block already carries provider-sourced red-flag/doctor-
// review text through its own template, and a second generic box on top of a real one would be
// redundant clutter, not a gap closed:
//
//   - B1-005 (the stage "target" facet) prints ChokingControl/HardExclusion/EscalationTriggers
//     from age_feeding_stage_master directly -- B1-006/007/008 share the template but not the
//     facet, and the other three facets print none of that.
//   - Six B1-TRACKER-01 blocks (B1-010, 013, 016, 017, 019, 021) already print
//     book1_monitoring_template.alarm_column/doctor_review_column as the grid's own "Warning:
//     when this needs attention" callout (tracker.html). B1-002, 020 and 031 have no monitoring
//     template behind them (020/031 are the two summary dashboards; 002 is a writable-only goal
//     table) and print nothing.
//   - B1-012 is the global red-flag block itself (B1-RED-01); B1-015/016 carry
//     IllnessBlock.RedFlags; B1-018 is the child's own safety card, already the most
//     safety-critical box in the book.
//
// The remaining eight are real gaps: B1-001 (profile), B1-002 (goal tracker), B1-003 (growth),
// B1-006/007/008 (the other three stage facets), B1-020/031 (the two dashboards). See
// docs/phase-3-book-engine.md's dated amendment for the source_id/evidence-join verification
// this list rests on.
var doctorApproachEligible = map[string]bool{
	"B1-001": true, "B1-002": true, "B1-003": true,
	"B1-006": true, "B1-007": true, "B1-008": true,
	"B1-020": true, "B1-031": true,
}

// vaccineScheduleRow is one row of book1_vaccine_schedule, read verbatim. age_min_months is
// kept as the provider's own text: most rows are numeric, but the risk-based rows ("Varies",
// "Any") are not, and forcing them to a number here would be a guess this project has no
// basis for.
// pendingDoctorNote is one deferred DraftDoctorApproachNote request, collected while
// AssembleBook1's block loop runs and drafted concurrently afterward -- see
// draftConcurrently (clinical_notes.go). idx is the section's position in b.Sections at the
// moment it was appended, which is stable afterward since nothing reorders b.Sections
// between collection and drafting.
type pendingDoctorNote struct {
	idx int
	req aidraft.DoctorApproachRequest
}

type vaccineScheduleRow struct {
	ScheduleID   string
	Age          string
	AgeMinMonths string
	Vaccine      string
	DoseOrEvent  string
}

// developmentMilestoneRow is one row of book1_development_milestone, read verbatim.
type developmentMilestoneRow struct {
	MilestoneID        string
	AgeReference       string
	AgeMonths          int
	Domain             string
	ReferenceMilestone string
	ConcernOrRedFlag   string
	ActionIfConcern    string
}

// nutritionTargetRow is the subset of nutrition_target_master's ~35 columns the Personal
// Nutrition Target page prints, read verbatim. TargetName and the ten *_action columns are
// short provider-authored phrases ("High priority", "Avoid excess sodium"), not full
// sentences -- verified live against NT00/NT01 -- so they print as a labelled table rather
// than being stitched into a paragraph. Book1Output is the provider's own declaration of
// what this page should contain ("Personal target summary; meal frequency; food-group
// guidance; monitoring"), the same shape as book1_content_block.parent_facing_output, so it
// is read the same way: split on its own separator and printed as the section's "this page
// covers" line, never as body prose.
type nutritionTargetRow struct {
	TargetName         string
	Book1Output        string
	ProteinAction      string
	IronAction         string
	CalciumAction      string
	FruitVegAction     string
	HydrationAction    string
	FreeSugarAction    string
	SodiumAction       string
	PortionAction      string
	MealFreqAction     string
	CarbohydrateAction string
}

// AssembleBook1 builds the Book 1 document for one child as of a given date.
//
// The second return names every block that was skipped and why, so a reviewer sees what the
// book does not contain rather than assuming the absence is deliberate.
//
// Book 1 consults no gate. It used to check the special-care stop before assembling
// anything, because it carries no recipe and so never reaches engine.Run; that stop is gone
// (see internal/engine/special_care.go and
// docs/superpowers/specs/2026-09-05-direct-generation-design.md), and nothing here refuses
// to produce a book. It does call engine.SelectTarget (the target-selection half
// of step 5), for the Personal Nutrition Target page -- narrower than a full engine.Run:
// no age/allergy/clinical filter and no recipe ranking, only "which of the thirteen
// NT00-NT12 rows applies to this child," the same question Book 2's recipe pages already
// answer for themselves.
func AssembleBook1(ctx context.Context, pool *pgxpool.Pool, s profile.Stored, asOf time.Time, opts ...AssembleOption) (Book1, []string, error) {
	ctx = aidraft.WithUsageBook(ctx, "book1")
	cfg := assembleOptions{drafter: aidraft.Disabled}
	for _, opt := range opts {
		opt(&cfg)
	}

	cp, dropped, err := s.ToChildProfile(asOf)
	if err != nil {
		return Book1{}, nil, fmt.Errorf("book: derive engine input: %w", err)
	}
	cp.ClinicalMarker = cfg.clinicalMarker
	if cp.RecipeHold() != nil {
		cfg.drafter = aidraft.Disabled
	}

	targetCode, targetReason, err := engine.SelectTarget(ctx, pool, cp)
	if err != nil {
		return Book1{}, nil, fmt.Errorf("book: select nutrition target: %w", err)
	}
	if cp.ClinicalMarker != "" {
		dropped = append(dropped, "Per-generation nutrition target: "+targetReason+". This selection is not saved to the child profile.")
	}
	nutritionTarget, err := loadNutritionTarget(ctx, pool, targetCode)
	if err != nil {
		return Book1{}, nil, fmt.Errorf("book: load nutrition target: %w", err)
	}
	macroGroups, err := loadMacroGroups(ctx, pool)
	if err != nil {
		return Book1{}, nil, fmt.Errorf("book: load macro groups: %w", err)
	}
	dataQuality := dataQualityChecklist(s)
	gaps, err := engine.AllergenScreeningGaps(ctx, pool, cp.Allergens)
	if err != nil {
		return Book1{}, nil, fmt.Errorf("book: allergen screening coverage: %w", err)
	}
	screeningWarning := allergenScreeningWarning(gaps)
	if screeningWarning != "" {
		dropped = append(dropped, screeningWarning)
	}
	suspectedWarning, err := suspectedAllergenRankingWarning(ctx, pool, cp.SuspectedAllergens)
	if err != nil {
		return Book1{}, nil, fmt.Errorf("book: suspected allergen ranking coverage: %w", err)
	}
	if suspectedWarning != "" {
		dropped = append(dropped, suspectedWarning)
	}
	clinicalActions, err := engine.ActiveClinicalRuleActions(ctx, pool, cp)
	if err != nil {
		return Book1{}, nil, fmt.Errorf("book: load active clinical rule actions: %w", err)
	}

	b := Book1{
		Metadata: Metadata{
			Title:          "My Child's Growth, Nutrition & Development Companion",
			BookVersion:    "V1",
			GenerationDate: asOf,
			Language:       bookLanguage(s.LanguageID),
			Logo:           logoDataURI,
		},
		Child: ChildSummary{
			DisplayName: s.DisplayName,
			DateOfBirth: s.DateOfBirth.UTC().Format("2006-01-02"),
			AgeMonths:   cp.AgeMonths,
			AgeLabel:    ageLabel(cp.AgeMonths),
			// Sex as stored -- there is no sex master to resolve an id against, and
			// inventing a display name for one would be a value with no source. Language
			// defaults to "English" when intake never captured one: see Language's own
			// doc comment on ChildSummary for why that default is not an invented fact.
			Sex:      s.Sex,
			Language: defaultLanguage(s.LanguageID),
			// Both lists, never only the confirmed one -- see allergyStatus.
			AllergyStatus:            allergyStatus(cp.Allergens, cp.SuspectedAllergens),
			AllergenScreeningWarning: screeningWarning,
			SuspectedAllergenWarning: suspectedWarning,
		},
		Letter:         letterPage(s.DisplayName),
		SignoffCredits: signoffCredits(),
	}

	// Most recent measurement only, rounded for display. Growth[0] is newest: profile.Load
	// orders them that way.
	if len(s.Growth) > 0 {
		g := s.Growth[0]
		b.Child.MeasuredOn = g.MeasuredOn.UTC().Format("2006-01-02")
		if g.WeightKg != nil {
			v := fmt.Sprintf("%.1f kg", *g.WeightKg)
			b.Child.WeightKg = &v
		}
		if g.HeightCm != nil {
			v := fmt.Sprintf("%.0f cm", *g.HeightCm)
			b.Child.HeightCm = &v
		}
	}

	// Loaded once, up front, and filtered per-block in Go below -- the same reason the block
	// query itself carries no WHERE on age: a row a SQL clause drops never reaches anything
	// that can report it, and that exact defect has already shipped on this branch.
	vaccines, err := loadVaccineSchedule(ctx, pool)
	if err != nil {
		return Book1{}, nil, fmt.Errorf("book: load vaccine schedule: %w", err)
	}
	milestones, err := loadDevelopmentMilestones(ctx, pool)
	if err != nil {
		return Book1{}, nil, fmt.Errorf("book: load development milestones: %w", err)
	}

	// Every block is selected, and age is applied in Go rather than in SQL. An age-excluded
	// block is a block this child's book deliberately does not contain, which is a fact the
	// caller needs; a WHERE clause would drop it before anything could record it.
	// Loaded once. Four queries for four tables, not one per block: thirty-two blocks against
	// four source tables would be a hundred and twenty-eight round trips to fetch forty-nine
	// rows, on a path that runs once per generated book.
	src, err := LoadBlockSources(ctx, pool)
	if err != nil {
		return Book1{}, nil, fmt.Errorf("book: load block sources: %w", err)
	}
	stageNow, stagePrev, stageNext, err := LoadAgeStages(ctx, pool, cp.AgeMonths)
	if err != nil {
		return Book1{}, nil, fmt.Errorf("book: load age stage: %w", err)
	}
	safety, err := loadSafetyCard(ctx, pool, s, cp)
	if err != nil {
		return Book1{}, nil, fmt.Errorf("book: load safety card: %w", err)
	}

	// The evidence join is LEFT, not INNER: three block_id/source_id values (B1-010, B1-018,
	// B1-022) have no matching book1_evidence_source row (verified live -- 13 evidence rows
	// against 32 blocks' source_id values), and none of doctorApproachEligible's eight blocks
	// is one of the three, so the join resolves cleanly for every block this feature actually
	// drafts for. See docs/phase-3-book-engine.md's dated amendment for the verification.
	rows, err := pool.Query(ctx, `
		SELECT b.block_id, b.book_order, coalesce(b.section, ''), coalesce(b.subsection, ''),
		       b.age_from_mo, b.age_to_mo, coalesce(b.part, ''), coalesce(b.content_purpose, ''),
		       coalesce(b.parent_facing_output, ''), coalesce(b.writable_fields, ''),
		       b.ai_can_draft, coalesce(b.source_id, ''),
		       coalesce(e.authority, ''), coalesce(e.topic, ''),
		       coalesce(e.how_used, ''), coalesce(e.important_limitation, '')
		FROM book1_content_block b
		LEFT JOIN book1_evidence_source e ON e.source_id = b.source_id
		ORDER BY b.book_order`)
	if err != nil {
		return Book1{}, nil, fmt.Errorf("book: load blocks: %w", err)
	}
	defer rows.Close()

	skipped := append([]string{}, dropped...)
	// Doctor-approach requests are collected here, not drafted inline: real Gemini calls are
	// network round trips, and up to eight of them run serially inside this loop was enough
	// on its own to push real generation time past even the print route's 180s budget once
	// GEMINI_API_KEY was actually wired to production. Drafted concurrently, bounded, after
	// the loop -- see draftConcurrently.
	var pendingDoctorNotes []pendingDoctorNote
	for rows.Next() {
		var blockID, sectionTitle, subsection, part, purpose, facing, writable string
		var aiCanDraft, evidenceSourceID, evidenceAuthority, evidenceTopic string
		var evidenceHowUsed, evidenceLimitation string
		var order int
		var ageFrom, ageTo *int
		if err := rows.Scan(&blockID, &order, &sectionTitle, &subsection, &ageFrom, &ageTo,
			&part, &purpose, &facing, &writable, &aiCanDraft, &evidenceSourceID,
			&evidenceAuthority, &evidenceTopic, &evidenceHowUsed, &evidenceLimitation); err != nil {
			return Book1{}, nil, fmt.Errorf("book: scan block: %w", err)
		}
		if (ageFrom != nil && cp.AgeMonths < *ageFrom) || (ageTo != nil && cp.AgeMonths > *ageTo) {
			skipped = append(skipped, omissionBlock+fmt.Sprintf(
				"%s (%s) covers %s and does not apply at %d months",
				blockID, sectionTitle, ageRangeLabel(ageFrom, ageTo), cp.AgeMonths))
			continue
		}
		tmpl, ok := blockTemplate[blockID]
		if !ok {
			skipped = append(skipped, omissionBlock+fmt.Sprintf(
				"%s (%s) has no template mapping and was not rendered", blockID, sectionTitle))
			continue
		}

		sec := Section{
			BlockID: blockID, TemplateID: tmpl, BookOrder: order,
			Title: sectionTitle, Subtitle: subsection, Part: part,
			// The block's own content_purpose and parent_facing_output. They are the
			// provider's sentences about why the page exists and what it covers -- the only
			// introductory prose these pages carry, and it is theirs rather than drafted here.
			Purpose: purpose,
			Covers:  splitDeclared(facing),
		}

		// The ai_can_draft gate is checked here, at data-load time, before this block is ever
		// a drafting candidate -- not after a draft comes back, which would mean the five
		// gated blocks were drafted for and then discarded. See TestDoctorApproachNoteNeverReachesGatedBlocks.
		//
		// The request is only built here; the real Gemini call is deferred to after this loop
		// (see pendingDoctorNotes above) so eight potential network round trips run
		// concurrently instead of serially blocking every other block's rendering.
		wantsDoctorNote := doctorApproachEligible[blockID] && aiCanDraft == "Y" && cfg.drafter != aidraft.Disabled
		var doctorReq aidraft.DoctorApproachRequest
		if wantsDoctorNote {
			doctorReq = aidraft.DoctorApproachRequest{
				BlockID:             blockID,
				Section:             sectionTitle,
				ContentPurpose:      purpose,
				ParentFacingOutput:  facing,
				EvidenceSourceID:    evidenceSourceID,
				EvidenceAuthority:   evidenceAuthority,
				EvidenceTopic:       evidenceTopic,
				HowUsed:             evidenceHowUsed,
				ImportantLimitation: evidenceLimitation,
			}
		}

		// A rendered section must carry content. Populating Rows/Cards/Callout here, per
		// template, is the other half of the block-vs-skip accounting above: a template
		// dispatch with nothing behind it is a heading over an empty table, which is the
		// defect this fix exists to close.
		switch tmpl {
		case "B1-PROFILE-01":
			sec.Rows = profileRows(b.Child)

		case "B1-VAX-01":
			var excluded int
			sec.Rows, excluded = vaccineRows(vaccines, cp.AgeMonths)
			if excluded > 0 {
				// Deliberately unmarked: the block itself IS rendered (it is about to be
				// appended to b.Sections below), so this must not carry omissionBlock and
				// must not be counted as a block-level skip by the conservation check in
				// TestEveryBlockIsEitherRenderedOrReported -- it is a note about which rows
				// within a rendered block were left out, not about the block being absent.
				skipped = append(skipped, fmt.Sprintf(
					"%d of %d vaccination-schedule rows for block %s (%s) are not yet due "+
						"at %d months and are left off this child's tracker",
					excluded, len(vaccines), blockID, sectionTitle, cp.AgeMonths))
			}
			if len(sec.Rows) == 0 {
				skipped = append(skipped, omissionBlock+fmt.Sprintf(
					"%s (%s) has no vaccination-schedule rows due at %d months and "+
						"was not rendered", blockID, sectionTitle, cp.AgeMonths))
				continue
			}

		case "B1-DEV-01":
			var excluded int
			// Two blocks share this template and take different slices of the same table.
			// See currentCheckpointRows.
			if blockID == "B1-011" {
				var checkpoint string
				sec.Rows, checkpoint, excluded = currentCheckpointRows(milestones, cp.AgeMonths)
				if checkpoint != "" {
					sec.Subtitle = subsection + " - " + checkpoint + " checkpoint"
				}
			} else {
				sec.Rows, excluded = milestoneRows(milestones, cp.AgeMonths)
			}
			if excluded > 0 {
				// See the vaccination-row note above: unmarked for the same reason -- the
				// block is rendered, this only reports rows within it.
				skipped = append(skipped, fmt.Sprintf(
					"%d of %d development-milestone rows for block %s (%s) are ahead of "+
						"this child's current age (%d months) and are left off this page",
					excluded, len(milestones), blockID, sectionTitle, cp.AgeMonths))
			}
			if len(sec.Rows) == 0 {
				skipped = append(skipped, omissionBlock+fmt.Sprintf(
					"%s (%s) has no development-milestone rows at or before %d months "+
						"and was not rendered", blockID, sectionTitle, cp.AgeMonths))
				continue
			}
			// The milestone table's own column widths. Only the domain and skill columns carry
			// text -- observation, date and concern are writing lines -- so an equal fifth each
			// squeezed the skill into four-line cells while three columns sat empty. Rows are
			// unbreakable, so every tall row wasted its own height at a page boundary.
			sec.Widths = ColumnWidths(
				[]string{"Domain", "Age-referenced skill from approved master",
					"Actual observation", "Observed date", "Concern / action"},
				milestoneWidthCells(sec.Rows))

		case "B1-RED-01":
			callout, ok := globalRedFlagCallout(milestones)
			if !ok {
				skipped = append(skipped, omissionBlock+fmt.Sprintf(
					"%s (%s) has no global red-flag row in book1_development_milestone "+
						"and was not rendered", blockID, sectionTitle))
				continue
			}
			sec.Callout = &callout

		case "B1-GROWTH-01":
			sec.Growth = growthRows(s.Growth)
			if len(sec.Growth) == 0 {
				skipped = append(skipped, omissionBlock+fmt.Sprintf(
					"%s (%s) has no recorded growth measurements for this child and was "+
						"not rendered", blockID, sectionTitle))
				continue
			}
			// A plain-language explainer, not an interpretation. It names the standard the
			// clinician's own z-score follows (WHO Child Growth Standards -- a real, citable
			// reference) and stops there: it never classifies what this child's own recorded
			// number means, because that is B1-004's job, and B1-004 stays deliberately
			// unmapped for exactly this reason -- see its own comment. Reading a band
			// ("within +/-2SD is typical") onto a specific recorded value here would be the
			// same invented interpretation this project already refuses at B1-004, just
			// relocated to a different page.
			zScoreLegend := Callout{
				Severity: "info",
				Heading:  "What is a z-score?",
				Body: "A z-score compares this child's measurement to the World Health " +
					"Organization's Child Growth Standards for children of the same age and " +
					"sex. It is recorded by the clinician at each visit, alongside their own " +
					"written interpretation in the table above. This page reports the numbers " +
					"as recorded; reading a trend across visits is a clinical judgement, not " +
					"something this book calculates -- ask your clinician what a specific " +
					"number means for this child.",
			}
			sec.Callout = &zScoreLegend

		case "B1-DAILY-01":
			sec.Domains, sec.Trackers = dailyDomains(src.Daily[blockID], src.Monitoring[blockID])

		case "B1-ILLNESS-01":
			for _, i := range src.Illness[blockID] {
				sec.Illness = append(sec.Illness, IllnessBlock{
					ID: i.IllnessBlockID, Situation: i.Situation,
					SupportiveMessage: i.SupportiveMessage, WhatToMonitor: i.WhatToMonitor,
					RedFlags: i.RedFlags, EngineLimit: i.EngineLimit,
				})
			}
			// All five book1_illness_feeding_block rows map to B1-015 alone (verified live
			// against book1_block_source) -- B1-016 and B1-017 share the same subject and
			// carry only a monitoring tracker, not their own illness rows. Gas/bloating is
			// the everyday complaint parents ask about right alongside constipation, and
			// book1_illness_feeding_block has no row for it: the table's five rows are fever,
			// diarrhoea, vomiting, constipation, recovery. This is the same zero-provider-
			// backing carve-out Book 2's clinical modification notes already use for
			// conditions the provider data does not document: generic, non-specific safe text
			// only, never a claim with no source behind it.
			if blockID == "B1-015" {
				sec.Illness = append(sec.Illness, gasBloatingSituation())
			}
			// B1-016 is the "supportive table" beside the situations and seeds a monitoring
			// template rather than illness rows. It renders the grid under the same heading.
			for _, m := range src.Monitoring[blockID] {
				sec.Trackers = append(sec.Trackers, trackerFromMonitoring(m))
			}

		case "B1-STAGE-01":
			sec.Stage = &StagePage{
				Current: stageNow, Prev: stagePrev, Next: stageNext,
				Facet: stageFacet[blockID],
			}
			if stageNow == nil {
				skipped = append(skipped, omissionBlock+fmt.Sprintf(
					"%s (%s) has no feeding stage at %d months: age_feeding_stage_master "+
						"ends at 216 months (eighteen years) and this block declares a wider "+
						"range. Recorded as GAP-027.", blockID, sectionTitle, cp.AgeMonths))
				continue
			}

		case "B1-SAFETY-01":
			sec.Safety = safety
			sec.Safety.ReactionLog = trackerFromWritable("Reaction record", writable, "As needed")

		case "B1-REFS-01":
			sec.Refs = src.Evidence[blockID]
			if len(sec.Refs) == 0 {
				skipped = append(skipped, omissionBlock+fmt.Sprintf(
					"%s (%s) has no rows in book1_evidence_source and was not rendered",
					blockID, sectionTitle))
				continue
			}

		case "B1-TRACKER-01":
			if blockID == "B1-002" {
				// B1-002 ("Goals agreed with family") has no input behind it anywhere in this
				// schema -- see "What the books know about a child" in CLAUDE.md -- so the
				// generic writable_fields fallback used to print a blank four-row form (Parent
				// priority / target date / notes) that could never carry a family's own words,
				// only reserve space for the doctor to write in during the visit. That is a
				// full extra table's worth of page, purely as stationery, for a page whose
				// Purpose/Covers text already says the same thing in one sentence. Replaced
				// with a single brief line instead of a form: see goalsAgreedProse.
				sec.Prose = []string{goalsAgreedProse}
			} else {
				sec.Trackers = trackerGrids(blockID, writable, src, cp.AgeMonths)
			}
		}

		// The last guard before a section is appended, and the one conservation accounting
		// cannot supply. "Rendered plus reported equals total" stayed true for the whole time
		// this book was printing headings over empty areas: a section counted as rendered and
		// a section that carries something are different claims.
		if !SectionHasContent(sec) {
			skipped = append(skipped, omissionBlock+fmt.Sprintf(
				"%s (%s) resolved to no content for this child and was not rendered",
				blockID, sectionTitle))
			continue
		}

		b.Sections = append(b.Sections, sec)
		if wantsDoctorNote {
			pendingDoctorNotes = append(pendingDoctorNotes,
				pendingDoctorNote{idx: len(b.Sections) - 1, req: doctorReq})
		}
	}
	if err := rows.Err(); err != nil {
		return Book1{}, nil, fmt.Errorf("book: block rows: %w", err)
	}

	// Drafted concurrently, bounded, all writing to their own distinct b.Sections index --
	// see draftConcurrently's own doc comment for why that needs no further synchronization.
	draftConcurrently(ctx, len(pendingDoctorNotes), func(ctx context.Context, i int) {
		p := pendingDoctorNotes[i]
		note, err := cfg.drafter.DraftDoctorApproachNote(ctx, p.req)
		if err == nil {
			b.Sections[p.idx].DoctorApproachNote = &note
		}
		// Drafting unavailable or the call failed: no note, never a half-built one, and
		// never a reason to fail the block -- the same fallback clinical_notes.go uses.
	})

	b.Sections = insertConnectSection(b.Sections)

	ntSec := nutritionTargetSection(targetCode, targetReason, nutritionTarget)
	if SectionHasContent(ntSec) {
		b.Sections = insertNutritionTargetSection(b.Sections, ntSec)
	} else {
		skipped = append(skipped, omissionBlock+fmt.Sprintf(
			"nutrition target %s has no printable guidance columns and was not rendered", targetCode))
	}

	// Omitted, not reported as a block-level skip: this page exists only when drafting
	// succeeds (see foodGroupPrioritySection's own doc comment), and "the model was not
	// asked" or "GEMINI_API_KEY is unset" is not the same category of absence as a real
	// provider block with no data for this child's age.
	fgSec := foodGroupPrioritySection(ctx, cfg.drafter, macroGroups, targetCode, nutritionTarget.TargetName, nutritionTarget)
	if SectionHasContent(fgSec) {
		b.Sections = insertFoodGroupPrioritiesSection(b.Sections, fgSec)
	}

	dqSec := dataQualitySection(dataQuality)
	if SectionHasContent(dqSec) {
		b.Sections = insertDataQualitySection(b.Sections, dqSec)
	}

	wfSec := whyTheseRecipesFitSection(cp, nutritionTarget.TargetName, targetReason,
		clinicalDomainNames(clinicalActions))
	if screeningWarning != "" {
		wfSec.Prose = append(wfSec.Prose, screeningWarning)
	}
	if suspectedWarning != "" {
		wfSec.Prose = append(wfSec.Prose, suspectedWarning)
	}
	if SectionHasContent(wfSec) {
		b.Sections = insertWhyRecipesFitSection(b.Sections, wfSec)
	}

	markSheetStarts(b.Sections)
	applyBook1RecipeHold(&b, cp.RecipeHold())

	return b, skipped, nil
}

// letterPage is Book 1's front-matter welcome, the same words for every family plus the
// child's own name. See LetterPage's doc comment for why this is a constant and not a query.
func letterPage(childName string) LetterPage {
	return LetterPage{
		Body: []string{
			fmt.Sprintf("Dear %s's family,", childName),
			"This book was put together after a real consultation, and it is meant to sit " +
				"on a shelf you actually reach for -- at 2am with a feverish toddler, at the " +
				"kitchen counter figuring out what to cook, at a check-up trying to remember " +
				"what the doctor said last time.",
			"Every number and every table in here is either something your clinician " +
				"recorded about your own child, or something the provider's own reference " +
				"material states outright. Where something is not yet known -- and a few " +
				"things genuinely are not -- we have left it blank rather than guess, because " +
				"a guess dressed up as a fact is worse than an honest gap.",
			"Raising a child is not a checklist, even though parts of this book look like " +
				"one. The tables are here to catch the things that are easy to forget in a " +
				"busy week; the rest -- the play, the meals, the ordinary time together -- is " +
				"the part no book can do for you, and the part that matters most.",
			"We hope this makes the everyday decisions a little easier.",
		},
	}
}

// signoffCredits is the sign-off page's four cards: the same words for every generated book.
// Author and Editor print with a name already on the card; Pediatrician and Dietician print
// blank. Every card still gets its own signature and date line on the page itself (see
// signoff.html) -- a printed name here is an attribution, not an approval, and this project
// never lets one stand in for the other.
func signoffCredits() []CreditRow {
	return []CreditRow{
		{Role: "Author", Name: "Dr. Arijit Sarkar"},
		{Role: "Pediatrician"},
		{Role: "Dietician"},
		{Role: "Editor & co-author", Name: "Soumyabrata Ghosh"},
	}
}

// defaultLanguage falls back to "English" for an intake that never captured a language_id.
// See ChildSummary.Language's own doc comment for why this is a product default (every book
// here already prints in English regardless) rather than an invented fact about the family.
func defaultLanguage(languageID string) string {
	if languageID == "" {
		return "English"
	}
	return languageID
}

// goalsAgreedProse replaces B1-002's writing form. Nothing in this schema records a family's
// priority goals -- see "What the books know about a child" in CLAUDE.md -- so a table here
// was never anything but blank lines reserved for someone else to fill in during the visit.
// One honest sentence in the space the provider's own Purpose/Covers text already occupies,
// instead of a page-length form promising the family a place to write.
const goalsAgreedProse = "Agreed and recorded with the family during the consultation itself, " +
	"not written in ahead of time here."

// gasBloatingSituation is the generic, non-specific carve-out entry for a condition
// book1_illness_feeding_block does not document. Universal, non-clinical guidance only --
// nothing here claims to be specific to this child or to any documented mechanism, the same
// posture the Book 2 clinical-modification carve-out already uses for gas/bloating.
func gasBloatingSituation() IllnessBlock {
	return IllnessBlock{
		ID:        "GENERIC-GAS",
		Situation: "Gas / bloating",
		SupportiveMessage: "Offer smaller, more frequent portions rather than one large " +
			"meal. Feed slowly and let your child pace themselves. Keep your child upright " +
			"for a while after feeding, and burp a younger baby during and after feeds.",
		WhatToMonitor: "General comfort and feeding pattern.",
		RedFlags: "Persistent crying, a hard or swollen belly, refusing feeds, fever, or " +
			"anything that worries you -- mention it to your doctor.",
		EngineLimit: "General guidance only, not specific to this child's condition or " +
			"diagnosis; there is no provider-authored feeding rule for this situation.",
		Source: "generic-no-provider-backing",
	}
}

// insertConnectSection adds "Being Together" (B1-CONNECT-01) right after Self-Care & Adaptive
// Skills (B1-027) and before Screen & Digital Habits (B1-028), verified live against
// book1_content_block.book_order (19 and 20). It sits there rather than anywhere else in Part
// J because it is thematically the page between "what this child can do for themselves" and
// "what the family watches on screens together" -- the relationship the rest of Part J's
// pages are implicitly about but never name.
//
// A synthetic section, not a book1_content_block row: there is no provider block for it, so
// it carries a project-local BlockID ("B1-CONNECT-01") that MustStartASheet does not
// recognise, meaning it flows onto whatever page has room exactly like every other Part J
// page -- see markSheetStarts.
func insertConnectSection(sections []Section) []Section {
	sec := connectSection()
	for i, s := range sections {
		if s.BlockID == "B1-028" {
			out := make([]Section, 0, len(sections)+1)
			out = append(out, sections[:i]...)
			out = append(out, sec)
			out = append(out, sections[i:]...)
			return out
		}
	}
	// B1-028 was skipped for this child (age-excluded or omitted) -- append at the end of Part
	// J's daily-life run instead of dropping the page. Same fallback shape as the loop's own
	// insertion order: content the child's book can carry is never silently left out because
	// its usual neighbour did not render.
	for i := len(sections) - 1; i >= 0; i-- {
		if sections[i].Part == "J" {
			out := make([]Section, 0, len(sections)+1)
			out = append(out, sections[:i+1]...)
			out = append(out, sec)
			out = append(out, sections[i+1:]...)
			return out
		}
	}
	return append(sections, sec)
}

// connectSection is "Being Together": generic, non-specific guidance on parent-child
// connection and everyday parenting style. See Section.Prose's doc comment for why this is
// hand-written rather than sourced -- neither book1_content_block nor
// book1_daily_life_module has a row for it, verified live.
func connectSection() Section {
	return Section{
		BlockID:    "B1-CONNECT-01",
		TemplateID: "B1-CONNECT-01",
		Title:      "Being Together",
		Subtitle:   "Connection, quality time & everyday parenting",
		Part:       "J",
		Prose: []string{
			"A few minutes of your full attention -- no phone, no chores, just talking, " +
				"playing or reading together -- is one of the simplest things you can offer " +
				"your child, and it does not need to be long to count. Children notice being " +
				"listened to more than they notice being entertained.",
			"There is no single right parenting style. What tends to help, across styles: " +
				"clear and consistent expectations, warmth even when correcting behaviour, " +
				"and treating mistakes as something to learn from rather than something to " +
				"punish harshly. Children copy what they see more than what they are told.",
			"Praise the effort, not just the result -- \"you kept trying\" lands differently " +
				"than \"you're so smart\", and it holds up better when something is hard.",
			"Mealtimes and bedtimes are also connection time, not just logistics. A short, " +
				"predictable routine around both gives a child something steady to expect, " +
				"which matters more to most children than the routine's exact content.",
			"None of this replaces professional guidance if you are genuinely concerned " +
				"about your child's behaviour, mood or development -- that is what the " +
				"red-flag pages elsewhere in this book, and your own clinician, are for.",
		},
	}
}

// milestoneWidthCells is the milestone table's text content in the shape ColumnWidths wants:
// the two columns that carry text, and empty strings for the three the parent fills.
func milestoneWidthCells(rows []Row) [][]string {
	out := make([][]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, []string{r.Label, r.Reference, "", "", ""})
	}
	return out
}

// markSheetStarts decides where Book 1 breaks.
//
// Sections flow. A break is emitted only before the first one and before the four full-page
// forms pagepolicy.go names; everything else runs on down the sheet and the next section starts
// wherever the last one ended.
//
// Three policies were printed and measured against the same child, counting pages whose lowest
// ink sits above 62% of the text block:
//
//	break before every block                   18 of 47 -- a three-line block took a whole sheet
//	break once per provider part               10 of 61
//	flow, breaking only for full-page forms      8 of 60
//
// So the provider's parts went the same way the per-block break did. They are a real grouping --
// profile with consultation summary, growth with its trend page -- and reading the printed book
// showed the grouping survives without a page break enforcing it, because the parts are already
// adjacent in book_order and each section carries its own heading and rule. What the break added
// was white paper.
//
// Run over the final slice rather than inside the assembly loop, because the loop appends only
// the blocks that survived omission and the first rendered section is not knowable until it has
// finished.
func markSheetStarts(sections []Section) {
	for i := range sections {
		s := &sections[i]
		// The first rendered section always starts a sheet: the contents page precedes it, and
		// letting it run on put Child Profile under a short contents list.
		s.StartsPart = i == 0 || MustStartASheet(s.BlockID)
	}
}

// loadVaccineSchedule reads all 44 rows of the IAP-ACVIP 2025 schedule. Unfiltered: age is
// applied by the caller, in Go, so an excluded row can be reported rather than silently
// dropped by a WHERE clause.
func loadVaccineSchedule(ctx context.Context, pool *pgxpool.Pool) ([]vaccineScheduleRow, error) {
	rows, err := pool.Query(ctx, `
		SELECT schedule_id, coalesce(age, ''), coalesce(age_min_months, ''),
		       coalesce(vaccine, ''), coalesce(dose_or_event, '')
		FROM book1_vaccine_schedule
		ORDER BY schedule_id`)
	if err != nil {
		return nil, fmt.Errorf("query vaccine schedule: %w", err)
	}
	defer rows.Close()

	var out []vaccineScheduleRow
	for rows.Next() {
		var v vaccineScheduleRow
		if err := rows.Scan(&v.ScheduleID, &v.Age, &v.AgeMinMonths, &v.Vaccine, &v.DoseOrEvent); err != nil {
			return nil, fmt.Errorf("scan vaccine schedule row: %w", err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("vaccine schedule rows: %w", err)
	}
	return out, nil
}

// loadDevelopmentMilestones reads all 33 rows of the milestone surveillance table.
// Unfiltered, for the same reason as loadVaccineSchedule.
func loadDevelopmentMilestones(ctx context.Context, pool *pgxpool.Pool) ([]developmentMilestoneRow, error) {
	rows, err := pool.Query(ctx, `
		SELECT milestone_id, coalesce(age_reference, ''), coalesce(age_months, 0),
		       coalesce(domain, ''), coalesce(reference_milestone, ''),
		       coalesce(concern_or_red_flag, ''), coalesce(action_if_concern, '')
		FROM book1_development_milestone
		ORDER BY age_months, milestone_id`)
	if err != nil {
		return nil, fmt.Errorf("query development milestones: %w", err)
	}
	defer rows.Close()

	var out []developmentMilestoneRow
	for rows.Next() {
		var m developmentMilestoneRow
		if err := rows.Scan(&m.MilestoneID, &m.AgeReference, &m.AgeMonths, &m.Domain,
			&m.ReferenceMilestone, &m.ConcernOrRedFlag, &m.ActionIfConcern); err != nil {
			return nil, fmt.Errorf("scan development milestone row: %w", err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("development milestone rows: %w", err)
	}
	return out, nil
}

// loadNutritionTarget reads the one nutrition_target_master row for an already-selected
// target code. A single row, not a slice: unlike the vaccine/milestone masters, this page
// needs only the child's own active target, not the other twelve.
func loadNutritionTarget(ctx context.Context, pool *pgxpool.Pool, targetCode string) (nutritionTargetRow, error) {
	var t nutritionTargetRow
	err := pool.QueryRow(ctx, `
		SELECT target_name, coalesce(book1_output, ''),
		       coalesce(protein_action, ''), coalesce(iron_action, ''),
		       coalesce(calcium_action, ''), coalesce(fruit_vegetable_action, ''),
		       coalesce(hydration_action, ''), coalesce(free_sugar_action, ''),
		       coalesce(sodium_action, ''), coalesce(portion_action, ''),
		       coalesce(meal_frequency_action, ''), coalesce(carbohydrate_action, '')
		FROM nutrition_target_master WHERE target_code = $1`, targetCode).Scan(
		&t.TargetName, &t.Book1Output, &t.ProteinAction, &t.IronAction, &t.CalciumAction,
		&t.FruitVegAction, &t.HydrationAction, &t.FreeSugarAction, &t.SodiumAction,
		&t.PortionAction, &t.MealFreqAction, &t.CarbohydrateAction)
	if err != nil {
		return nutritionTargetRow{}, fmt.Errorf("query nutrition target %s: %w", targetCode, err)
	}
	return t, nil
}

// nutritionTargetDomainLabels pairs each *_action column with the label it prints under, in
// print order. A fixed order rather than column order in the query, because the reference
// page groups protein/iron/calcium/fruit-veg before the feeding-pattern columns
// (portion/frequency/carbohydrate) and free-sugar/sodium/hydration sit with the group they
// read closest to -- this is a presentation choice, not a data one, and every value printed
// is still the provider's own verbatim column.
func nutritionTargetDomainLabels(t nutritionTargetRow) []Row {
	var out []Row
	for _, d := range []struct{ label, value string }{
		{"Protein", t.ProteinAction},
		{"Iron", t.IronAction},
		{"Calcium", t.CalciumAction},
		{"Fruit & vegetables", t.FruitVegAction},
		{"Hydration", t.HydrationAction},
		{"Free sugar", t.FreeSugarAction},
		{"Sodium", t.SodiumAction},
		{"Portion", t.PortionAction},
		{"Meal frequency", t.MealFreqAction},
		{"Carbohydrate", t.CarbohydrateAction},
	} {
		if d.value == "" {
			continue
		}
		out = append(out, Row{Label: d.label, Note: d.value})
	}
	return out
}

// nutritionTargetSection builds the Active Nutrition Target page.
//
// Deliberately not titled "Personal Nutrition Target": B1-005/B1-006 already carry that
// exact section name verbatim from the provider's own book1_content_block ("Personal
// Nutrition Target" / "Daily nutrition target" and "Meal-wise feeding plan") -- two blank
// writable forms, unrelated to nutrition_target_master. This page sits right beside them in
// the book, and printing near-identical titles for two different things was found by
// printing the book and reading it. "Active Nutrition Target" reuses this project's own
// existing term for the same concept (models.EngineResult.ActiveTarget) rather than
// coining a new name.
//
// targetReason is the engine's own explanation for why this target applies (age band,
// clinician marker, or the NT00 fallback) -- engine.SelectTarget already computes it for
// Book 2's recipe pages, and this reuses it rather than re-deriving a second explanation
// that could disagree with the first.
func nutritionTargetSection(targetCode, targetReason string, t nutritionTargetRow) Section {
	return Section{
		BlockID:    "B1-NUTRITION-01",
		TemplateID: "B1-NUTRITION-01",
		Title:      "Nutrition Ranking",
		Subtitle:   "Active Nutrition Target",
		Part:       "B",
		Purpose: fmt.Sprintf(
			"Ranked against the %s target (%s) -- the same rubric this child's Book 2 recipes "+
				"are scored against, so the two books agree on what \"a good recipe for this "+
				"child\" means.", t.TargetName, targetReason),
		Covers: splitDeclared(t.Book1Output),
		Rows:   nutritionTargetDomainLabels(t),
	}
}

// insertNutritionTargetSection places the nutrition-target page immediately after Growth
// (B1-003, Part B) -- the reference document's own placement, and the natural one: a
// family reads what was measured, then what it is being ranked against. Falls back to the
// end of Part B if B1-003 was age-excluded or otherwise not rendered for this child, the
// same fallback shape insertConnectSection uses for its own anchor block.
func insertNutritionTargetSection(sections []Section, sec Section) []Section {
	for i, s := range sections {
		if s.BlockID == "B1-003" {
			out := make([]Section, 0, len(sections)+1)
			out = append(out, sections[:i+1]...)
			out = append(out, sec)
			out = append(out, sections[i+1:]...)
			return out
		}
	}
	for i := len(sections) - 1; i >= 0; i-- {
		if sections[i].Part == "B" {
			out := make([]Section, 0, len(sections)+1)
			out = append(out, sections[:i+1]...)
			out = append(out, sec)
			out = append(out, sections[i+1:]...)
			return out
		}
	}
	return append(sections, sec)
}

// loadMacroGroups reads the real, closed food_group_macro vocabulary -- the only food-source
// names DraftFoodGroupPriorities is allowed to use. Deduplicated: food_group_macro has one
// row per fine-grained ingredient food_group, several of which share a macro_group.
func loadMacroGroups(ctx context.Context, pool *pgxpool.Pool) ([]string, error) {
	rows, err := pool.Query(ctx, `SELECT DISTINCT macro_group FROM food_group_macro ORDER BY 1`)
	if err != nil {
		return nil, fmt.Errorf("query macro groups: %w", err)
	}
	defer rows.Close()

	var out []string
	for rows.Next() {
		var g string
		if err := rows.Scan(&g); err != nil {
			return nil, fmt.Errorf("scan macro group: %w", err)
		}
		out = append(out, g)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("macro group rows: %w", err)
	}
	return out, nil
}

// nutritionActionsByLabel builds the nutrient-name -> guidance-text map
// DraftFoodGroupPriorities grounds on, reusing the same nutritionTargetRow the Active
// Nutrition Target page already loaded rather than a second query. Only the four nutrients
// this project actually has a well-established food-group link for are offered -- portion,
// meal frequency and carbohydrate describe *how much/how often*, not *which food group*, and
// feeding a nutrient with no real food-group answer to the model would only invite it to
// guess one.
func nutritionActionsByLabel(t nutritionTargetRow) map[string]string {
	return map[string]string{
		"Protein":            t.ProteinAction,
		"Iron":               t.IronAction,
		"Calcium":            t.CalciumAction,
		"Fruit & vegetables": t.FruitVegAction,
	}
}

// validateFoodGroupPriorities is the mechanical guardrail the schema's enum is not trusted to
// be sufficient on its own (the same posture validateInventedRecipe already takes toward
// inventedRecipeSchema's ingredient_id enum): every row's FoodGroup must be one of the real
// macro groups fed in, and every row's Nutrient must be one of the real nutrients fed in. A
// row that fails either check is dropped rather than the whole page failing -- one bad row
// from the model is not a reason to withhold the rows that did ground correctly.
func validateFoodGroupPriorities(rows []aidraft.FoodGroupPriority, allowedGroups, allowedNutrients map[string]bool) []aidraft.FoodGroupPriority {
	var out []aidraft.FoodGroupPriority
	for _, r := range rows {
		if !allowedGroups[r.FoodGroup] || !allowedNutrients[r.Nutrient] {
			continue
		}
		out = append(out, r)
	}
	return out
}

// foodGroupPrioritySection asks the configured Drafter to link the child's active nutrition
// target's real per-nutrient guidance to real food-group names, and builds the page from
// whatever survives validateFoodGroupPriorities.
//
// Why a grounded LLM draft rather than a hand-written Go rule table (e.g. "iron priority ->
// pulses, leafy greens, animal protein"): no table in this schema maps a nutrient to a food
// group. nutrition_target_master's *_action columns state a nutrient's role in prose but name
// no food source; food_group_macro groups ingredients by mass composition, not by nutrient
// relevance. A hand-written rule linking the two would be this project's own invented
// nutrition-science claim, sourced from nothing in the corpus -- worse than a disclosed,
// grounded draft, because it would read as authoritative fact with no source attached at all.
// The grounded version at least names its two real sources and is Go-side re-validated
// against the real, closed food_group_macro vocabulary before a word of it prints.
//
// Related but distinct from migration 0020's "recipe_composition_share is deliberately NOT
// PRINTED IN BOOK 2" call: that decision was about page-budget cost on a recipe card, a
// different page shape (a per-recipe bar chart) and a different question (mass composition of
// one dish) than this page's macro-group labels on a Book 1 page with no recipe card
// competing for space. Named here rather than treated as silently re-opening that decision.
//
// Returns a zero Section (no content, never inserted) when drafting is unavailable -- no
// GEMINI_API_KEY, a failed call, or every returned row failing validation -- the same
// omit-rather-than-half-build convention every other Drafter caller in this package follows.
func foodGroupPrioritySection(ctx context.Context, drafter aidraft.Drafter, macroGroups []string, targetCode, targetName string, t nutritionTargetRow) Section {
	actions := nutritionActionsByLabel(t)
	draft, err := drafter.DraftFoodGroupPriorities(ctx, aidraft.FoodGroupPriorityRequest{
		TargetCode: targetCode, TargetName: targetName, Actions: actions, MacroGroups: macroGroups,
	})
	if err != nil {
		return Section{}
	}

	allowedGroups := make(map[string]bool, len(macroGroups))
	for _, g := range macroGroups {
		allowedGroups[g] = true
	}
	allowedNutrients := make(map[string]bool, len(actions))
	for n := range actions {
		allowedNutrients[n] = true
	}
	rows := validateFoodGroupPriorities(draft.Rows, allowedGroups, allowedNutrients)
	if len(rows) == 0 {
		return Section{}
	}

	sec := Section{
		BlockID:    "B1-FOODGROUPS-01",
		TemplateID: "B1-FOODGROUPS-01",
		Title:      "Nutrition Ranking",
		Subtitle:   "Food Groups & Nutrient Priorities",
		Part:       "B",
		Purpose: fmt.Sprintf("Where the %s target's own priority nutrients are commonly "+
			"found, among the food groups this book actually uses.", targetName),
	}
	for _, r := range rows {
		sec.Rows = append(sec.Rows, Row{Label: r.Nutrient, Note: r.FoodGroup})
	}
	return sec
}

// insertFoodGroupPrioritiesSection places Food Groups & Nutrient Priorities immediately
// after the Active Nutrition Target page (B1-NUTRITION-01) -- the reference document's own
// order.
func insertFoodGroupPrioritiesSection(sections []Section, sec Section) []Section {
	for i, s := range sections {
		if s.BlockID == "B1-NUTRITION-01" {
			out := make([]Section, 0, len(sections)+1)
			out = append(out, sections[:i+1]...)
			out = append(out, sec)
			out = append(out, sections[i+1:]...)
			return out
		}
	}
	return append(sections, sec)
}

// whyTheseRecipesFitSection is a rule-based, static-sentence page -- never a query, never a
// drafted paragraph. Same posture as gasBloatingSituation/connectSection: one canned
// sentence per real flag the child's profile actually carries, and no sentence at all for a
// flag that is empty (no "diet: not specified" filler -- absence is silence here, the same
// rule the rest of this book applies to a missing value).
func whyTheseRecipesFitSection(cp models.ChildProfile, targetName, targetReason string, clinicalDomains []string) Section {
	var prose []string

	if cp.DietType != "" || cp.Vegan {
		diet := strings.ToLower(cp.DietType)
		if cp.Vegan {
			diet = "vegan"
		}
		prose = append(prose, fmt.Sprintf(
			"Recipe selection applies the recorded %s food practice. Non-vegetarian and eggetarian "+
				"practices also permit vegetarian recipes; vegan selection additionally excludes recorded animal food groups and milk tags.", diet))
	}
	if len(cp.Allergens) > 0 {
		prose = append(prose, fmt.Sprintf(
			"Confirmed allergies recorded: %s. Recipe selection excludes matching recorded allergen tags "+
				"and documented ingredient overrides. This does not establish the absence of unrecorded allergens.", strings.Join(cp.Allergens, ", ")))
	}
	if len(cp.SuspectedAllergens) > 0 {
		prose = append(prose, fmt.Sprintf(
			"Suspected allergies recorded: %s. Matching recorded tags lower the ranking of existing recipes; "+
				"this declaration does not exclude those recipes.", strings.Join(cp.SuspectedAllergens, ", ")))
	}
	if cp.RegionCulture != "" {
		prose = append(prose, fmt.Sprintf(
			"Recipes matching the recorded region, %s, receive a ranking preference. Other regions remain eligible.", cp.RegionCulture))
	}
	if cp.BudgetBand != "" {
		prose = append(prose, fmt.Sprintf(
			"Recipes matching the recorded %s budget receive a ranking preference. Other budget bands remain eligible.", strings.ToLower(cp.BudgetBand)))
	}
	if cp.MaxPrepTimeMin > 0 || cp.MaxCookTimeMin > 0 {
		prose = append(prose, "Recorded preparation and cooking time limits narrow the recipe list when matches exist. "+
			"If no recipes meet those limits, selection retains the recipes without applying the time limits.")
	}
	for _, domain := range clinicalDomains {
		prose = append(prose, fmt.Sprintf(
			"%s has matching recorded clinical rules. These rules do not exclude recipes or change their ranking; "+
				"feeding notes may appear where supported content is available.", domain))
	}
	if targetName != "" {
		prose = append(prose, fmt.Sprintf(
			"Recipes are ranked against the %s target (%s), the same target the Active "+
				"Nutrition Target page names.", targetName, targetReason))
	}

	return Section{
		BlockID:    "B1-WHYFIT-01",
		TemplateID: "B1-WHYFIT-01",
		Title:      "Personalisation",
		Subtitle:   "Why These Recipes Fit",
		Part:       "B",
		Purpose:    "What this child's own recorded profile changed about this book, and how.",
		Prose:      prose,
	}
}

// clinicalDomainNames dedupes ActiveClinicalRuleActions down to the distinct
// ClinicalDomain values -- a child can trigger several rules in the same domain (e.g. two
// constipation-related rules), and whyTheseRecipesFitSection wants one sentence per domain,
// not one per rule.
func clinicalDomainNames(actions []engine.ClinicalRuleAction) []string {
	seen := map[string]bool{}
	var out []string
	for _, a := range actions {
		if a.ClinicalDomain == "" || seen[a.ClinicalDomain] {
			continue
		}
		seen[a.ClinicalDomain] = true
		out = append(out, a.ClinicalDomain)
	}
	return out
}

// insertWhyRecipesFitSection uses the same anchor cascade as insertRecipeLinkIndexSection:
// after Food Groups & Nutrient Priorities if it rendered, else after the Active Nutrition
// Target page. Because AssembleSet's own Recipe Link Index insertion targets the identical
// anchor, inserting there always lands the two in the reference document's own order --
// Nutrition Target, Food Groups, Recipe Link Index, Why These Recipes Fit -- regardless of
// which of the two insertions runs first (this one always runs first, inside AssembleBook1,
// since it needs no Book 2; AssembleSet's insertion at the same anchor point then lands
// between the anchor and this section, never after it).
func insertWhyRecipesFitSection(sections []Section, sec Section) []Section {
	for _, anchor := range []string{"B1-FOODGROUPS-01", "B1-NUTRITION-01"} {
		for i, s := range sections {
			if s.BlockID == anchor {
				out := make([]Section, 0, len(sections)+1)
				out = append(out, sections[:i+1]...)
				out = append(out, sec)
				out = append(out, sections[i+1:]...)
				return out
			}
		}
	}
	return append(sections, sec)
}

// dataQualityRow is one line of the "what's recorded" checklist: a fact this project can
// actually check (a row exists in a per-child table), never a field with no query behind
// it. book1_vaccine_schedule and book1_monitoring_template are reference masters, not a
// per-child vaccination or medicine record -- there is no child_vaccination or
// child_medicine table in this schema -- so "vaccination status known" and "medicines
// noted", both on the reference page, are deliberately not asked here: a field that would
// read "Recorded" for every child regardless of what actually happened is not an
// information-quality signal, it is a decoration.
type dataQualityRow struct {
	Field    string
	Recorded bool
}

// dataQualityChecklist checks what is actually on file for this child, reading the already-
// loaded profile.Stored directly rather than querying child_growth_measurement/child_allergen/
// child_clinical_condition/child_preference.
//
// Deliberately not a DB query: generation does not require a stored child at all (see
// internal/book/set.go and POST /api/books/generate's own doc comment) -- a growth
// measurement or allergen declared inline on a one-off request never reaches those tables,
// so querying them would misreport a real, present answer as "Not recorded" for exactly the
// console's primary action. s.Growth/s.Allergens/s.Conditions/s.Preferences are populated
// identically whichever path built s, which is the one property this function actually
// needs.
func dataQualityChecklist(s profile.Stored) []dataQualityRow {
	return []dataQualityRow{
		{Field: "Growth measurement recorded", Recorded: len(s.Growth) > 0},
		{Field: "Allergy status declared", Recorded: len(s.Allergens) > 0},
		{Field: "Clinical condition history recorded", Recorded: len(s.Conditions) > 0},
		{Field: "Feeding / diet practice declared", Recorded: s.DietType != "" || s.Vegan},
		{Field: "Food preferences recorded", Recorded: len(s.Preferences) > 0},
	}
}

// dataQualitySection builds the "What Is Known" checklist page. A summary of what is
// already true, not a form -- no writing lines, no callout, just what this project can
// actually verify against the child's own stored rows.
func dataQualitySection(rows []dataQualityRow) Section {
	sec := Section{
		BlockID:    "B1-DATAQUALITY-01",
		TemplateID: "B1-DATAQUALITY-01",
		Title:      "Data Quality",
		Subtitle:   "What Is Known So Far",
		Part:       "A",
		Purpose: "What this book actually has on file for this child, checked against the " +
			"stored record rather than assumed.",
	}
	for _, r := range rows {
		status := "Not recorded"
		if r.Recorded {
			status = "Recorded"
		}
		sec.Rows = append(sec.Rows, Row{Label: r.Field, Note: status})
	}
	return sec
}

// insertDataQualitySection places the checklist immediately after Child Profile (B1-001,
// Part A) -- the reference document's own placement, and the natural one: identity first,
// then what is and isn't known about this child, before anything built from either.
func insertDataQualitySection(sections []Section, sec Section) []Section {
	for i, s := range sections {
		if s.BlockID == "B1-001" {
			out := make([]Section, 0, len(sections)+1)
			out = append(out, sections[:i+1]...)
			out = append(out, sec)
			out = append(out, sections[i+1:]...)
			return out
		}
	}
	return append([]Section{sec}, sections...)
}

// recipeLinkIndexSection builds the Recipe Link Index page from an already-computed
// []ChapterRange -- see ChapterRecipeIndex in book2.go for where the real data comes from.
// Only ever built by AssembleSet, since it needs a Book 2 to cross-reference.
func recipeLinkIndexSection(chapters []ChapterRange) Section {
	return Section{
		BlockID:    "B1-RECIPEINDEX-01",
		TemplateID: "B1-RECIPEINDEX-01",
		Title:      "Recipes",
		Subtitle:   "Recipe Link Index",
		Part:       "B",
		Purpose: "Which of this book's recipes back each Book 2 chapter, by their real " +
			"recipe number and ID -- a page reference here always points at something the " +
			"accompanying Book 2 actually contains. No day is assigned to any recipe: which " +
			"one a family cooks on which day is theirs to choose, not this book's to decide.",
		RecipeLinkIndex: chapters,
	}
}

// insertRecipeLinkIndexSection places the Recipe Link Index immediately after Food Groups &
// Nutrient Priorities (B1-FOODGROUPS-01) if that page rendered for this child, else
// immediately after Personal Nutrition Target (B1-NUTRITION-01) -- the reference document's
// own order, held correct regardless of which of this project's own new pages a given
// child's book actually carries.
func insertRecipeLinkIndexSection(sections []Section, sec Section) []Section {
	for _, anchor := range []string{"B1-FOODGROUPS-01", "B1-NUTRITION-01"} {
		for i, s := range sections {
			if s.BlockID == anchor {
				out := make([]Section, 0, len(sections)+1)
				out = append(out, sections[:i+1]...)
				out = append(out, sec)
				out = append(out, sections[i+1:]...)
				return out
			}
		}
	}
	return append(sections, sec)
}

// parseAgeMonths reads book1_vaccine_schedule.age_min_months, which is text so that the
// risk-based rows can hold "Varies" and "Any" rather than a number nobody supplied. ok is
// false for exactly those rows, and the caller treats "no numeric bound" as "cannot be
// excluded", the same convention ageRangeLabel uses for a nil block bound.
func parseAgeMonths(raw string) (float64, bool) {
	v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

// vaccineRows builds the B1-VAX-01 rows for one child: due-by-now doses only, oldest due
// first. A dose whose due age is still ahead of the child is excluded and counted, not
// dropped silently -- the risk-based rows ("Varies", "Any") have no numeric due age and are
// never excluded on this basis, sorted after every dated row.
func vaccineRows(vaccines []vaccineScheduleRow, ageMonths int) ([]Row, int) {
	type candidate struct {
		row     Row
		dueAt   float64
		numeric bool
	}

	var included []candidate
	excluded := 0
	for _, v := range vaccines {
		due, numeric := parseAgeMonths(v.AgeMinMonths)
		if numeric && due > float64(ageMonths) {
			excluded++
			continue
		}
		ref := v.Vaccine
		if v.DoseOrEvent != "" && !strings.Contains(ref, v.DoseOrEvent) {
			ref = ref + ", " + v.DoseOrEvent
		}
		included = append(included, candidate{
			row:     Row{Label: v.Age, Reference: ref},
			dueAt:   due,
			numeric: numeric,
		})
	}

	sort.SliceStable(included, func(i, j int) bool {
		if included[i].numeric != included[j].numeric {
			return included[i].numeric
		}
		return included[i].dueAt < included[j].dueAt
	})

	out := make([]Row, len(included))
	for i, c := range included {
		out[i] = c.row
	}
	return out, excluded
}

// milestoneRows builds the B1-DEV-01 rows for one child: milestones at or before the
// child's current age, in age order -- the surveillance record of what has already been
// reached, never a prediction of what is still ahead.
func milestoneRows(milestones []developmentMilestoneRow, ageMonths int) ([]Row, int) {
	var out []Row
	excluded := 0
	for _, m := range milestones {
		if m.AgeMonths > ageMonths {
			excluded++
			continue
		}
		out = append(out, Row{Label: m.Domain, Reference: m.ReferenceMilestone, Note: m.AgeReference})
	}
	return out, excluded
}

// currentCheckpointRows is B1-011's half of the milestone table: the checkpoint the child is
// at, not the whole history behind them.
//
// B1-011 and B1-014 both map to B1-DEV-01 and both called milestoneRows, so they printed the
// identical table twice in one book -- forty-odd rows, then the same forty-odd rows. The
// workbook distinguishes them plainly: B1-011 is "Ideal/reference vs actual table" over 0-72
// months, B1-014 is "Detailed comparison table" over 0-216. Surveillance is about where the
// child is now; the detailed table is the reference chart behind it.
//
// The checkpoint is the latest age_reference at or before the child's age. Every milestone
// sharing that reference prints, so a domain with nothing at this checkpoint is absent rather
// than back-filled from an earlier one -- which would state a skill as current when the
// provider recorded it for a younger age.
func currentCheckpointRows(milestones []developmentMilestoneRow, ageMonths int) ([]Row, string, int) {
	checkpoint := -1
	for _, m := range milestones {
		if m.AgeMonths <= ageMonths && m.AgeMonths > checkpoint {
			checkpoint = m.AgeMonths
		}
	}
	if checkpoint < 0 {
		return nil, "", len(milestones)
	}

	var out []Row
	var label string
	excluded := 0
	for _, m := range milestones {
		if m.AgeMonths != checkpoint {
			excluded++
			continue
		}
		if label == "" {
			label = m.AgeReference
		}
		out = append(out, Row{Label: m.Domain, Reference: m.ReferenceMilestone, Note: m.AgeReference})
	}
	return out, label, excluded
}

// globalRedFlagCallout builds B1-012's single warning panel from the one milestone row the
// provider marked domain "Global red flag" -- the age-independent regression flag, not any
// one of the 32 age-specific concern/action pairs. B1-DEV-01 already prints every
// age-appropriate milestone as a row with its own reference; this is the standing caution
// that applies regardless of which of those the child has or has not reached, which is why
// no age filtering applies here the way it does for the other two tables.
func globalRedFlagCallout(milestones []developmentMilestoneRow) (Callout, bool) {
	for _, m := range milestones {
		if m.Domain == "Global red flag" {
			return Callout{
				Severity: "warning",
				Heading:  m.ConcernOrRedFlag,
				Body:     m.ActionIfConcern,
			}, true
		}
	}
	return Callout{}, false
}

// profileRows builds B1-PROFILE-01's rows from ChildSummary, which is already populated by
// the time this runs. Label carries the fact name; Note carries the recorded value, or is
// left empty so the template's own fallback prints a writing line -- an honest gap rather
// than a fabricated one, for a measurement nothing upstream has recorded.
//
// Feeding stage is deliberately not a row. Nothing populated it, so it printed a permanent
// blank line on every book -- and unlike weight or height, it is not an observation for a
// parent to write in: it is a fact the corpus can derive, from age against
// age_feeding_stage. A blank line invites someone to hand-enter a value the system should
// already know. It returns as a row when that join is built, not before.
// growthRows turns the child's stored measurements into B1-003's monitoring table, oldest
// first so the page reads as a trend down the column rather than backwards.
//
// profile.Load returns them newest first, which is right for "what is this child's current
// weight" and wrong for a monitoring table, so they are reversed here rather than the loader
// being changed under the other callers that depend on its order.
//
// A measurement absent from a visit formats to empty and the template draws a writing line.
// Nothing is carried forward from an earlier visit to fill it: a weight from three months ago
// printed on today's row would read as today's weight.
func growthRows(ms []profile.GrowthMeasurement) []GrowthRow {
	rows := make([]GrowthRow, 0, len(ms))
	for i := len(ms) - 1; i >= 0; i-- {
		m := ms[i]
		r := GrowthRow{
			MeasuredOn:     m.MeasuredOn.UTC().Format("2006-01-02"),
			Interpretation: m.Interpretation,
			MeasuredBy:     m.MeasuredBy,
		}
		if m.WeightKg != nil {
			r.WeightKg = fmt.Sprintf("%.1f kg", *m.WeightKg)
		}
		if m.HeightCm != nil {
			r.HeightCm = fmt.Sprintf("%.1f cm", *m.HeightCm)
		}
		if m.HeadCircumferenceCm != nil {
			r.HeadCircumCm = fmt.Sprintf("%.1f cm", *m.HeadCircumferenceCm)
		}
		r.ZScores = formatZScores(m)
		rows = append(rows, r)
	}
	return rows
}

// formatZScores renders whichever z-scores a clinician recorded, labelled so a reader knows
// which is which, and nothing at all when none were recorded.
//
// Only recorded values appear. A missing z-score is not shown as a dash or a zero, both of
// which read as a measurement, and none is ever computed here -- see GrowthRow.ZScores.
func formatZScores(m profile.GrowthMeasurement) string {
	var parts []string
	for _, z := range []struct {
		label string
		value *float64
	}{
		{"weight-for-age", m.WeightForAgeZ},
		{"height-for-age", m.HeightForAgeZ},
		{"BMI-for-age", m.BMIForAgeZ},
	} {
		if z.value != nil {
			parts = append(parts, fmt.Sprintf("%s %+.1f", z.label, *z.value))
		}
	}
	return strings.Join(parts, "; ")
}

func profileRows(c ChildSummary) []Row {
	rows := []Row{
		{Label: "Child's name", Note: c.DisplayName},
		{Label: "Date of birth", Note: c.DateOfBirth},
		{Label: "Age", Note: c.AgeLabel},
		{Label: "Sex", Note: c.Sex},
		{Label: "Language", Note: c.Language},
		{Label: "Allergy status", Note: c.AllergyStatus},
	}

	weight := ""
	if c.WeightKg != nil {
		weight = *c.WeightKg
		if c.MeasuredOn != "" {
			weight += " (measured " + c.MeasuredOn + ")"
		}
	}
	rows = append(rows, Row{Label: "Weight", Note: weight})

	height := ""
	if c.HeightCm != nil {
		height = *c.HeightCm
		if c.MeasuredOn != "" {
			height += " (measured " + c.MeasuredOn + ")"
		}
	}
	rows = append(rows, Row{Label: "Height", Note: height})

	return rows
}

// ageRangeLabel renders a block's applicable age window for the skip reason. An open end is
// printed as open rather than as a number, because a bound nobody set is not a bound of zero.
func ageRangeLabel(from, to *int) string {
	switch {
	case from == nil && to == nil:
		return "every age"
	case from == nil:
		return fmt.Sprintf("up to %d months", *to)
	case to == nil:
		return fmt.Sprintf("from %d months", *from)
	default:
		return fmt.Sprintf("%d-%d months", *from, *to)
	}
}

func ageLabel(months int) string {
	if months < 24 {
		return fmt.Sprintf("%d months", months)
	}
	y, m := months/12, months%12
	if m == 0 {
		return fmt.Sprintf("%d years", y)
	}
	return fmt.Sprintf("%d years %d months", y, m)
}

// allergyStatus renders the allergy line both books print on the child's profile page. One
// function, called by both assemblers, so the two books can never disagree about a child's
// allergy status.
//
// It takes both lists because internal/profile splits them: only a confirmed allergen
// reaches models.ChildProfile.Allergens and is filtered on, while a suspected one goes to
// SuspectedAllergens and, per the provider's AS-002 (hard_block = N), ranks recipes down
// without excluding any. A page that printed only the confirmed list would tell a parent
// with a clinician-recorded suspected peanut allergy "No known food allergy reported" while
// the book still carried peanut recipes, which is the confident-wrong output CLAUDE.md names
// as the dangerous failure. So the suspected groups are named, and the line states what the
// engine actually did with them -- the recorded status and AS-002's own consequence, not a
// clinical sentence composed here.
//
// A resolved allergen is deliberately absent from this line: it excludes nothing and is
// history rather than current status. ToChildProfile already emits a note saying so, and
// that note reaches both books' omission list.
func allergyStatus(confirmed, suspected []string) string {
	var parts []string
	if len(confirmed) > 0 {
		parts = append(parts, "Confirmed: "+strings.Join(confirmed, ", "))
	}
	if len(suspected) > 0 {
		parts = append(parts, "Suspected, not confirmed: "+strings.Join(suspected, ", ")+
			". A suspected allergen ranks recipes down and raises a review flag, and does "+
			"not exclude anything (AS-002), so recipes containing it are not filtered out "+
			"of this book")
	}
	if len(parts) == 0 {
		// The prototype's own wording for the empty case, and correct only when both lists
		// are empty. An empty string here would render a blank cell that reads as an
		// unanswered question rather than a recorded negative.
		return "No known food allergy reported"
	}
	return strings.Join(parts, ". ")
}

// dailyDomains pairs each daily-life module with the tracker grid its block seeds.
//
// The pairing is positional only when the counts agree; otherwise every module gets every
// grid the block seeded. B1-030 is the case that forces this: it carries two modules (school
// and behaviour) and two monitoring templates, and they line up, while B1-023 carries two
// modules against one shared tracker. Guessing a correspondence where the seed declares none
// would put a behaviour grid under a school heading.
func dailyDomains(mods []DailyLifeModule, mons []MonitoringTemplate) ([]DailyDomain, []TrackerSpec) {
	out := make([]DailyDomain, 0, len(mods))
	for _, m := range mods {
		out = append(out, DailyDomain{
			ID: m.DailyLifeID, Domain: m.Domain, AgeContext: m.AgeContext,
			Reference: m.Reference, Goal: m.Goal, RedFlag: m.RedFlag,
			Referral: m.Referral, AILimit: m.AILimit, Display: m.Display,
		})
	}

	// One tracker per domain only when the counts line up. B1-030 is the case that works that
	// way: two modules (school, behaviour) and two monitoring templates, one each.
	if len(mons) == len(mods) {
		for i := range out {
			t := trackerFromMonitoring(mons[i])
			// The module's own book1_display names the form -- "Sleep diary", "Dental
			// tracker" -- which is what a parent looking for it on the page reads. The
			// monitoring template's section/parameter title is an internal label.
			if out[i].Display != "" {
				t.Title = out[i].Display
			}
			// The two masters say the same thing in two columns, and printing both put two
			// warning boxes on one page saying the same words twice: the dental domain's
			// "Dental pain, swelling, trauma, visible caries concern" against its tracker's
			// "Pain/swelling/trauma/caries concern". The domain's is the fuller sentence, so
			// it is the one that prints; suppressing the shorter copy is not dropping
			// provider content, it is declining to print the same content twice. Same for the
			// reviewer line against the domain's own referral.
			if out[i].RedFlag != "" {
				t.Alarm = ""
			}
			if out[i].Referral != "" {
				t.Review = ""
			}
			out[i].Tracker = &t
		}
		return out, nil
	}

	// Otherwise the block's trackers belong to the block, not to any one domain, and print
	// once after all of them.
	//
	// B1-023 is why. It carries two modules -- toilet-training readiness and daytime progress
	// -- against one shared PM-TOIL-01, and attaching that one tracker to each domain printed
	// the identical seven-column grid twice on consecutive pages. Two copies of one form is
	// not two forms; it is the same page turning up again, which is exactly what a reader
	// calls filler.
	var shared []TrackerSpec
	for _, m := range mons {
		shared = append(shared, trackerFromMonitoring(m))
	}
	return out, shared
}

// dashboardBlocks are the two blocks that summarise across every domain rather than naming
// source rows: B1-020's weekly dashboard and B1-031's daily-life dashboard. They carry no seed
// rows, because listing every monitoring template against them would be a second copy of that
// table which drifts the moment the provider edits one.
var dashboardBlocks = map[string]bool{"B1-020": true, "B1-031": true}

// trackerGrids builds the forms for a B1-TRACKER-01 block.
//
// Three sources in priority order, and the order matters. A monitoring template is the
// provider's full column specification -- reference, actual, date, notes, alarm, reviewer --
// so it wins wherever the seed names one. A block's own writable_fields is the fallback for
// the blocks that declare a form and have no template behind them (B1-002's goal table,
// B1-010's reaction log). A block with neither returns nothing and is reported as an omission
// by the caller's SectionHasContent guard.
func trackerGrids(blockID, writable string, src BlockSources, ageMonths int) []TrackerSpec {
	if dashboardBlocks[blockID] {
		return dashboardGrids(src.AllMonitoring, ageMonths)
	}
	var out []TrackerSpec
	for _, m := range src.Monitoring[blockID] {
		out = append(out, trackerFromMonitoring(m))
	}
	if len(out) == 0 {
		// No title on the fallback grid. It used to take the block's section title, which
		// the page head already prints two lines above it -- so the page read
		// "CONSULTATION SUMMARY" as its heading and "CONSULTATION SUMMARY" again as the
		// caption of the only thing on it. A monitoring template's grid keeps its own
		// title, because that names a parameter the heading does not.
		if t := trackerFromWritable("", writable, ""); t != nil {
			out = append(out, *t)
		}
	}
	return out
}

// dashboardGrids builds the summary dashboards from every monitoring template.
//
// One row per parameter rather than one grid per parameter: a dashboard is the overview page,
// and eighteen separate seven-row grids is eighteen pages of the same thing the per-domain
// blocks already print. The columns are the provider's own reference and actual column names
// taken from the first template, because every row shares the shape even where the wording
// differs -- and where it differs, the parameter's own reference text prints in its row.
func dashboardGrids(all []MonitoringTemplate, ageMonths int) []TrackerSpec {
	if len(all) == 0 {
		return nil
	}
	// One row per monitoring parameter, with the area and the provider's reference already
	// printed. Only the columns the parent fills -- actual, date, note -- are writing lines.
	//
	// The alternative, and the first attempt, was eighteen blank rows under five headings.
	// It conserved perfectly, tested green, and was useless on paper: a form that does not
	// say what belongs on each line is not a form. Every filled cell here is a provider
	// string, so nothing is gained by leaving it out except the reader's ability to use it.
	rows := make([][]string, 0, len(all))
	for _, m := range all {
		area := m.Section
		if m.Parameter != "" && m.Parameter != m.Section {
			area = m.Section + ": " + m.Parameter
		}
		rows = append(rows, []string{area, m.Reference})
	}
	cols := []string{"Area", "Reference", "Actual", "Date", "Note"}
	return []TrackerSpec{{
		Title:     "Every area, one page",
		Frequency: "At each review",
		Columns:   cols,
		Widths:    ColumnWidths(cols, rows),
		Prefilled: rows,
		Review:    "Bring this page to the follow-up visit.",
	}}
}

// loadSafetyCard builds B1-018 from the child's own record, not from the corpus.
//
// Confirmed and suspected stay in separate lists all the way to the page: they carry
// different instructions, and a merged list loses which is which.
//
// Choking rules are NOT filtered by age, deliberately. age_band on choking_texture_safety is
// prose -- "<5 years", "All pediatric ages", "Young child" -- and turning that into a numeric
// comparison means deciding what "young child" means, which is a clinical boundary this
// project has no source for and would be inventing. The whole table prints with age_band as
// its own visible column, so a reader sees which rule applies to whom and the judgement stays
// with the person holding the book. It is eight rows; there is no cost to printing them all.
func loadSafetyCard(ctx context.Context, pool *pgxpool.Pool, s profile.Stored, cp models.ChildProfile) (*SafetyCard, error) {
	card := &SafetyCard{
		Confirmed: append([]string{}, cp.Allergens...),
		Suspected: append([]string{}, cp.SuspectedAllergens...),
	}

	// Column names are choking_texture_safety's own: food_or_form, risk_form, default_action,
	// age_band. safe_modification is deliberately not read -- it is the provider's adaptation
	// text and belongs to the recipe engine's substitution path, not to a safety card whose
	// whole job is to state the rule without qualifying it.
	rows, err := pool.Query(ctx, `
		SELECT coalesce(food_or_form, ''), coalesce(risk_form, ''),
		       coalesce(default_action, ''), coalesce(age_band, '')
		FROM choking_texture_safety
		ORDER BY hazard_id`)
	if err != nil {
		return nil, fmt.Errorf("query choking rules: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var c ChokingRule
		if err := rows.Scan(&c.Food, &c.Risk, &c.Rule, &c.AgeFor); err != nil {
			return nil, fmt.Errorf("scan choking rule: %w", err)
		}
		card.Choking = append(card.Choking, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("choking rules: %w", err)
	}

	return card, nil
}

// stageFacet says which slice of age_feeding_stage_master each feeding block prints.
//
// Four blocks share one template, and without this they shared one page: the same twenty-row
// table, four times consecutively, which is what "generated filler" looks like from a reader's
// side even when every row is the provider's own text. The split is the workbook's, taken from
// each block's declared table_or_format and parent_facing_output rather than chosen here:
//
//	B1-005 "Daily target table"                -> what and how much, across a day
//	B1-006 "Meal schedule table"               -> when meals happen, and their texture
//	B1-007 "Age-specific guidance + checklist" -> how the caregiver feeds, not what
//	B1-008 "Comparison table"                  -> only the before/after stages
//
// The safety callouts (choking, hard exclusions, escalation triggers) print on the target
// page alone. Repeating a warning on four consecutive pages is how a warning stops being read.
var stageFacet = map[string]string{
	"B1-005": "target",
	"B1-006": "schedule",
	"B1-007": "approach",
	"B1-008": "comparison",
}
