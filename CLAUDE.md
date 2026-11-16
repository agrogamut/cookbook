# MadamGY Recipe Engine

Constraint-driven pediatric recipe finder. An operator enters a child profile (age, diet,
allergies, clinical condition, region, budget) and the engine returns the recipes that are
safe and appropriate for that child.

**This is an internal tool.** Staff use it to serve families; families never touch it. No
parent, and no member of the public, is a user. That is a product decision with real
consequences for the UI - see "Frontend" below - and it does not soften a single rule in
"Hard rule: never invent data". An operator reading a wrong number will repeat it to a
parent, so the data has to be right for exactly the same reasons it always did.

Source data is 14 Excel workbooks in `data/provider/`, authored by an external clinical
data provider, plus two external datasets in `data/external/` used for verification and
gap-filling. Scope is India and Bangladesh, weighted toward West Bengal.

Phase 1 (make the data usable) is built: schema, importer, ranker, integrity suite and
external enrichment. Phase 2 is built too: the 14-step engine in `internal/engine/`, the Go
API in `internal/api/`, and the Next.js operator console in `web/`. Phase 3, the Book
Engine, is specified and not started - see `docs/phase-3-book-engine.md`.

Nothing in the dataset is approved. The provider's `Review_Status` and `Data_Quality` flags
stay verbatim and are surfaced, never overridden - see "Nothing is approved" below.

## Hard rule: never invent data

This is the highest-priority rule in this file. It outranks convenience, deadlines, and
demo polish.

**Every value that reaches a user must trace to a verified source.** A verified source is
one of exactly three things:

1. The provider's workbooks in `data/provider/`.
2. A named external dataset from the "External datasets" table below, with its row id and
   URL recorded.
3. A documented computation over (1) or (2), where the formula lives in this file and the
   result is labelled `derived`.

Anything else is invented and does not ship. Specifically forbidden:

- Filling a gap with a plausible-looking number. No estimated nutrition, no guessed
  min-age, no invented allergen tag, no made-up cost.
- Writing recipe text, preparation steps, safety notes or clinical advice from scratch.
- Generating placeholder rows to make a filter return results, or to make a page look full.
- Substituting a "close enough" ingredient, region or nutrient value without recording the
  substitution and its confidence.
- Presenting a computed score, ranking or badge as though a clinician assigned it.

**When data is missing, the correct output is an explicit gap** - `null`, "not available",
a disabled filter option, or a shorter result list. An honest empty field beats a
confident wrong one, and in a pediatric feeding context the wrong one is the dangerous
failure mode. Never paper over a gap; surface it and log it in the gap register.

Any derived value carries three things in the schema: the formula reference, the source
rows it came from, and a confidence or match score where a join was involved. If you
cannot supply all three, the value is not derived - it is invented, and it does not go in.

### Amendment - AI-drafted recipe content authorized (2026-08-24)

The prohibition above on "Writing recipe text, preparation steps, safety notes or
clinical advice from scratch" is narrowed by an explicit operational decision, not
repealed wholesale. Books are now signed off by a director and a dietitian, on
paper, before reaching a family - that physical review is what makes AI-drafted
*prose* acceptable here. Nothing about fabricated **data values** changes: nutrition
figures, allergen tags, min-ages and every other data field this rule covers stay
exactly as forbidden to invent as before.

What's now allowed:

- AI (Gemini) may draft per-recipe preparation text and symptom-specific
  modification notes for conditions the provider data actually documents
  (constipation, diarrhea, vomiting, fever/recovery/low appetite, picky eating -
  grounded in `clinical_rule_master.book2_action` and `Required_Modification`,
  not invented from nothing).
- For conditions with zero provider backing (gas/bloating, a child wanting to eat
  more) - generic, non-specific safe text only ("offer smaller portions, don't
  force, mention it to your doctor if it continues"), never a specific claim with
  no source behind it.
- AI may invent an entirely new recipe (ingredients and method included) as a
  fallback, only when a chapter would otherwise fall short of its recipe-count
  target after real corpus recipes are exhausted - constrained to real
  `ingredient_master` rows only, and the same age/allergy/texture hard filters
  real recipes go through. Every invented recipe carries an internal source flag
  distinguishing it from a real corpus row, for audit purposes, whether or not
  that distinction is shown to the reader.
- Content generation is live, per book request, not pre-generated into a reviewed
  library. The system does not gate on a human having read the specific draft
  text before it prints - the printed signature page is the entire review
  mechanism, and verifying a human actually read the book before signing it is a
  process outside this codebase's responsibility.

What's unchanged:

- No AI-generated images, anywhere. This is the part that has never moved. The
  clause that used to follow it - "food photography comes from a real, licensed
  photo dataset, matched by dish format then re-ranked by name/ingredient
  similarity" - described the sanctioned *alternative*, and that pipeline was
  deleted on 2026-09-06 (migration `0031`, see "Book 2 has no pictures on a recipe
  page" below). Nothing replaces it, because a recipe page prints no picture at
  all. If food photography is ever wanted again, this is still the only acceptable
  way to get it: a real, licensed dataset, matched at format level. Generating one
  remains forbidden whether or not any pipeline exists.
- The `ai_can_draft = 'N'` gate on the five Book 1 blocks (vaccination schedule,
  milestone surveillance, developmental red flags, development-by-age,
  reference/disclaimer) is untouched. This decision applies to Book 2 recipe
  content; it does not reopen those five blocks.
- Per-row provider `Review_Status`/`Data_Quality` flags stay verbatim, surfaced,
  never overridden - this decision is about document-level banners and new
  AI-drafted prose, not about the provider's own data flags.

### Amendment - Book 1 generic-guidance carve-out (2026-08-25)

Two pieces of static, hand-written (not AI-drafted, not per-child) content were
added to Book 1 for conditions with **zero provider backing**, extending the
same zero-provider-backing carve-out the 24 August ruling already uses for
Book 2's gas/bloating modification notes ("generic, non-specific safe text
only, never a claim with no source behind it") to Book 1 for the first time:

- **Gas / bloating**, appended to the illness-feeding page (`B1-015`).
  `book1_illness_feeding_block` has five rows - fever, diarrhoea, vomiting,
  constipation, recovery - and no sixth. Verified live against
  `book1_block_source`.
- **"Being Together"** (`B1-CONNECT-01`), a synthetic section with no
  `book1_content_block` row, inserted between Self-Care & Adaptive Skills
  (`B1-027`) and Screen & Digital Habits (`B1-028`). Neither
  `book1_content_block` nor `book1_daily_life_module` carries anything on
  mother-child bonding, quality time or general parenting style, verified
  live against both tables.

Both are static Go constants (`gasBloatingSituation`, `connectSection` in
`internal/book/book1.go`), not Gemini-drafted and not reader-disclosed as a
distinct content class - matching the existing recipe-content posture, the
provenance lives on the struct (`IllnessBlock.Source`, never printed) for an
operator to check before the signature page, not on the printed page.

This does not touch the `ai_can_draft = 'N'` gate, does not draft against any
of the five gated blocks, and does not classify a child's own recorded
z-score - the growth page's new "what is a z-score?" explainer names WHO
Child Growth Standards as the standard in use and stops there, deliberately:
interpreting a specific recorded number stays `B1-004`'s job, and `B1-004`
stays unmapped for exactly that reason.

### Amendment - per-recipe Draft label dropped from the printed page (2026-08-25)

`RecipeCard.ReviewStatus` (verbatim from the provider's `Review_Status` column, e.g.
`Draft - Culinary/Nutrition/Clinical Review Required`) stops printing on Book 2's recipe
page (`internal/book/templates/book2/recipe.html`). Every one of 940 recipes carries the
same value, so it printed as thirty identical "Draft" lines through one child's book -
noise repeated at every card, not information a family could act on differently card to
card. The same call applies to `food_safety_sop.review_status` (`SafetyGuideline.Status`)
on the kitchen-safety chapter (`book2/safety.html`) - it dropped the `Status` column from
both SOP tables, for the identical reason: eight more repeated "Draft" cells, one per rule
row, on a page that is not where a document's review state belongs.

Three more printed sentences went the same day, same reasoning, none of them the
per-row `Review_Status`/`Data_Quality` flag itself: the "Shared method (GAP-001)" side-note
on a recipe page (told a family the paragraph beside it was generic and not written for
their dish - `MethodIsProviderBoilerplate` stays true on the struct, the operator still
sees it pre-signoff); the "unverified remainder stands on the provider's food-group
planning figure..." sentence under a recipe's nutrition panel (the honest IFCT-coverage
percentage and its bar stay exactly as printed - that is the derived-value confidence this
file's hard rule requires, not a review-status caveat, and deleting the number itself would
have been inventing full verification); and the kitchen-safety standfirst's "has not yet
resolved to a full reference (GAP-028)" clause. All three said, in effect, "this specific
line was not written or checked as carefully as the rest of the book" - which is a
different claim from the provider's `Review_Status` flag (which says the whole dataset has
not been through clinical review) and belongs even less on a signed, family-facing page.
`GAP-001` and `GAP-028` are unaffected as gap-register entries; only their in-book
footnotes are gone.

**What this does not touch, on purpose:** `book1_illness_feeding_block.book_engine_limit`
("General guidance only, not specific to this child's condition...") and the daily-life
`AILimit`/stage `domain-limit` text keep printing verbatim. Those are a permanent clinical
scope statement - the same kind of thing as "this book does not replace your doctor," which
a fully reviewed, signed document still carries - not a temporary "not yet reviewed" flag.
`B1-REFS-01`'s per-source `important_limitation` column (`book1_evidence_source`) is
unaffected for the same reason: "Use validated z-score module," "Does not replace clinical
assessment" are facts about what each cited source can and cannot support, not a statement
about this book's own review status.

This narrows, again, the same line the 24 August ruling drew and the 25 August carve-out
above left standing: **document-level banners and repeated per-card status text are this
project's call; the provider's own data flag is not.** `Review_Status` still stays
verbatim in `RecipeCard.ReviewStatus` on the struct and the JSON API - the operator
console's fact-check surface still needs it, and nothing here changes what
`nutrition_discrepancy_report` or any audit view shows. What changes is one thing: a
family reading a signed, physically-delivered book no longer sees the row's own draft
status repeated as if it were still unresolved.

This is sound specifically because the sign-off page (`book1/signoff.html`,
`book2/signoff.html`) is the single place that status belongs now: one real clinician
signature covers the whole document, rather than a legalese line repeated on every
page nobody reads twice. A book with no sign-off page, or generated for internal
console preview rather than a signed physical copy, still carries the same struct field
- this decision is about what a family-facing recipe card prints, not about deleting the
flag from the data model.

### Amendment - generated blank prescription page in Book 1 (2026-08-25)

Book 1 gained a new unconditional page, `B1-PRESCRIPTION-01`
(`internal/book/templates/book1/prescription.html`), printed between the sign-off page and
the back cover for every child. It answers a real request - "generate the prescription from
the form inputs, not just merge a file in" - with a boundary rather than a feature: no
provider workbook defines a prescription (verified live against the imported schema), and
a real prescription's actual content - a clinical finding, a diagnosis, a drug name and
dose, a referral priority - is clinical judgement, not data. That is a harder line than
anything else this project auto-drafts: the Book 2 recipe-content ruling (18/24 August)
licenses paraphrasing real provider rows into prose; generating a drug name and dose from
form answers would be prescribing, which nothing in this codebase has a basis to do. This
line holds independently of the 2026-09-05 gate removal, and is now the harder of the two:
that amendment removed the gates that refused to *generate a book*, and did not give this
project a basis to write a prescription it never had.

So the page prints exactly two kinds of thing:

- **The child's own identity** - name, date of birth, age - already recorded on
  `child_profile` and printed everywhere else in this book, prefilled the same way B1-001
  already does.
- **Blank writing lines for everything else**, including the examining doctor's own name.
  Nothing this project collects names who will actually see a specific child at a specific
  visit, and printing a guess would misattribute a real clinical document to the wrong
  person - worse than leaving it blank.

The six "Priority recommendations" row labels (Growth evaluation, Growth record, Clinical
history, Examination, Investigations, Feeding support) are a static, hand-written scaffold
(`prescriptionPriorities` in `types.go`) - generic clinical-note headings, not this child's
data, the same "static, hand-written, zero-provider-backing" class the 25 August
generic-guidance carve-out already established for Book 1. Every recommendation cell beside
them is blank.

This is the honest version of the page a real doctor separately produced for one child
(`prescription.pdf`, merged into that child's Book 1 by hand rather than generated - see the
per-book physical sign-off amendment: a printed name is not an approval, and neither is a
filled prescription until the physical page carries a real signature). This page is what
every other child's Book 1 carries instead: the layout, with nothing claimed that no
clinician has yet said.

### Amendment - Gemini wired to production, four real-data Book 1 pages added (2026-08-26)

`GEMINI_API_KEY` was loaded by `internal/config` from the start but nothing ever built an
`aidraft.Drafter` from it - every real `/api/books/generate*` request ran with
`aidraft.Disabled` regardless of whether the key was set. `internal/api/handlers.Handlers`
now carries a `Drafter`, constructed once at boot in `cmd/server/main.go` via
`aidraft.NewClient` (fail-open on an empty key, same as it has always been optional), and
threaded through every `AssembleBook1`/`AssembleBook2`/`AssembleSet` call site via
`WithDrafter`.

Four new Book 1 pages followed, matching a user-supplied external reference document
page-for-page except where this project's existing hard rules already forbid the match (no
diagnosis, no drug name/dose, no invented weekly meal schedule - see the Prescription
amendment above and the standing `RotationPlan = nil` refusal in `book2.go`):

- **Active Nutrition Target** (`B1-NUTRITION-01`) - `engine.selectTarget` is now exported
  (`SelectTarget`) so Book 1 can call the same target-selection step Book 2's recipes are
  already ranked against, then prints `nutrition_target_master`'s real per-axis `*_action`
  columns as a labelled table. No drafting: the columns are already short, well-formed
  provider phrases, and stitching them into a paragraph would be a formatting choice
  dressed as content. Named "Active Nutrition Target," not "Personal Nutrition Target" -
  `book1_content_block`'s own B1-005/B1-006 blocks already carry that exact section title
  verbatim (two unrelated blank writable forms), found by printing the book and reading it.
- **Data Quality** (`B1-DATAQUALITY-01`) - a checklist of what is actually on file for this
  child, reading the already-loaded `profile.Stored` directly rather than querying
  `child_growth_measurement`/`child_allergen`/etc: a book generated inline via
  `POST /api/books/generate` (the console's primary action) never writes those tables at
  all, so querying them would misreport real, present inline data as "Not recorded" for
  every request that does not persist a child first. "Vaccination status known" and
  "medicines noted," both on the reference page, are deliberately absent - no
  `child_vaccination` or `child_medicine` table exists in this schema, and a field that
  would read "Recorded" for every child regardless of what happened is not an honest
  quality signal.
- **Recipe Link Index** (`B1-RECIPEINDEX-01`) - real chapter title, real continuous recipe
  numbering, real `RecipeID`s, built from an *already-assembled* Book 2
  (`ChapterRecipeIndex` in `book2.go`) rather than a second independent selection - a
  second engine run could legitimately invent-fill a different short chapter than the one
  actually printed alongside it. Only buildable in `AssembleSet`, since a standalone Book 1
  request has no Book 2 to reference; that book carries no such page, an honest structural
  omission. No day of the week is ever assigned to a recipe - the range is within a
  chapter, never a schedule, per the standing rotation-plan refusal.
- **Why These Recipes Fit** (`B1-WHYFIT-01`) - rule-based, not drafted: one canned sentence
  per real profile flag the child actually has (diet, confirmed/suspected allergens,
  region, budget, active clinical domains, the active nutrition target), built in Go and
  keyed on real data, the same static-constant posture `gasBloatingSituation`/
  `connectSection` already use. No sentence for an absent flag.

**Food Groups & Nutrient Priorities** (`B1-FOODGROUPS-01`) is the one new page built from a
grounded LLM draft rather than a raw column read or a hand-written rule - the first place
this project's drafting is used to *synthesize* two real sources rather than paraphrase one.
No table anywhere in this schema maps a nutrient to a food group:
`nutrition_target_master`'s `*_action` columns state a nutrient's role in prose but name no
food source, and `food_group_macro` groups ingredients by mass composition, not by nutrient
relevance. A hand-written Go rule linking the two ("iron priority -> pulses, leafy greens,
animal protein") would be this project's own invented nutrition-science claim, sourced from
nothing in the corpus - worse than a disclosed, grounded draft, because it would read as
authoritative fact with no source attached at all. `aidraft.DraftFoodGroupPriorities` grounds
on the child's real active-target action text plus the real, closed `food_group_macro`
vocabulary; the prompt forbids naming any food group outside that list and any nutrient claim
absent from the fed-in text; the response schema constrains `food_group` to an enum over the
real vocabulary; and `internal/book`'s `validateFoodGroupPriorities` re-checks every returned
row against the same real lists before a word reaches a page, dropping any row that fails
rather than withholding the whole page for one bad row. Related but distinct from migration
`0020`'s "`recipe_composition_share` is deliberately NOT PRINTED IN BOOK 2" call: that
decision was about page-budget cost on a recipe card, a different page shape (a per-recipe
bar chart) and a different question (mass composition of one dish) than this page's
macro-group labels on a Book 1 page with no recipe card competing for space. Named here
rather than treated as silently re-opening that decision. The page does not render at all -
never a half-built one - when drafting is unavailable, matching every other `Drafter` caller's
omit-rather-than-half-build convention.

**Two defects found only by actually turning Gemini on**, neither visible with
`aidraft.Disabled` (which is what every prior test run and every prior review of this
feature exercised):

1. `internal/api/router.go`'s print-route group wrapped a `middleware.Timeout(180s)` inside
   a router that had already applied `middleware.Timeout(30s)` globally. Nested
   `context.WithTimeout` calls compose as the *minimum* of the two deadlines, so the outer
   30s always won regardless of the inner 180s - a pre-existing bug the router's own comment
   had once (correctly) diagnosed and (incorrectly) "fixed" by nesting a longer timeout
   inside the shorter one, which never actually took effect. It stayed invisible because no
   request got close enough to 30s to expose it until real, serial Gemini calls did. Fixed
   by making the two timeout scopes sibling route groups off the bare router instead of
   nested ones.
2. Real per-recipe/per-block Gemini calls were made serially - inline inside
   `AssembleBook1`'s block-loading loop and Book 2's `loadRecipeCards` row scan - which is
   fine at zero real network latency (`aidraft.Disabled` returns instantly) but is a real,
   additive cost against a live API: up to eight `DraftDoctorApproachNote` calls in Book 1,
   and one `DraftModificationNote` call per matching recipe in Book 2 (a 30-recipe book with
   an active clinical condition can match a dozen or more). Both call sites now collect their
   requests during the synchronous DB scan and defer the actual network calls to
   `draftConcurrently` (`clinical_notes.go`), bounded at `maxDraftConcurrency = 6`, run once
   the scan finishes. Each concurrent call writes to its own distinct location (a
   `b.Sections` index in Book 1, a result slice merged into the `byRecipeID` map
   single-threaded after every goroutine joins in Book 2) rather than a shared one, so no
   further synchronization was needed beyond that discipline.

Also: `aidraft.modelName` was pinned to `gemini-2.5-flash`, which the API now rejects with
`404 Not Found` ("no longer available to new users") - found the same way, by making a real
call instead of trusting `aidraft.Disabled` to prove the wiring. Bumped to
`gemini-3.6-flash`, the model the API's own error message named as the replacement.

### Amendment - a third defect found only by a real paid key: one stalled call, no bound (2026-08-26)

The two production defects above were found and fixed with a free-tier key that hit its
20-request daily quota partway through verification, which left one thing unverified: what a
real, unlimited key actually does end to end. It surfaced a third defect neither of the first
two testing passes could have - `aidraft.perCallTimeout` did not exist yet, so nothing bounded
an individual Gemini request against anything but the whole request's print-route deadline.

A live run against a deliberately worst-case profile - two allergen exclusions plus an active
clinical condition, narrow enough to exhaust real corpus recipes and trip the AI-invented-recipe
fallback (`internal/book/invented.go`, the 24 August amendment's `DraftInventedRecipe` path) in
more than one chapter - hit a single call that sat in IO wait for over five minutes with no
response and no error, confirmed by a `SIGQUIT` goroutine dump pointing straight at
`DraftInventedRecipe` <- `generateInventedCard` <- `inventCard` <- `topUpInvented` <-
`AssembleBook2`, called synchronously with nothing bounding it but the caller's own context.
Every one of that afternoon's earlier failures - three separate runs, each dying at exactly the
router's timeout boundary with `context deadline exceeded` - was this same defect, not the
drafting-volume latency it was first assumed to be: `draftConcurrently`'s own batches (doctor
notes, modification notes, food-group priorities) measured 50-100s combined in the same runs,
comfortably inside budget on their own.

Fixed with `aidraft.perCallTimeout = 75 * time.Second`, wrapping all four `geminiClient` methods
individually via `context.WithTimeout(ctx, perCallTimeout)` in `draft.go` - which only ever
tightens whatever deadline the caller's own context already carries, never loosens it. 75s was
set from real measurement, not guessed: every one of this package's calls, including
`DraftInventedRecipe`'s large-schema request (its `ingredient_id` enum runs to several hundred
real `ingredient_master` rows), completed within a minute against the live API when tested
directly outside the request path.

Two smaller findings from the same live-key session, both real and both now fixed:

- `gemini-2.5-pro` also 404s ("no longer available to new users... use
  models/gemini-3.1-pro-preview"), and `gemini-3.6-flash` itself turned out to spend real
  thinking tokens on every call regardless of prompt simplicity (500-900 thinking tokens, 12-60s
  measured, on a two-sentence paraphrase task) - Flash's usual speed edge does not hold for this
  workload, so `modelName` moved to `gemini-3.1-pro-preview`, the API's own named replacement,
  rather than staying on a nominally-faster tier that was not actually faster in practice.
- `router.printTimeout` moved from 180s to 480s. Real assembly on the worst-case profile above -
  every drafting call now individually bounded, none hanging - measured at 3m17s total, with PDF
  printing itself under a second once assembly finishes; 480s leaves real margin above that
  measured number rather than an arbitrary round one.

## Communication and attribution rules

- Never mention claude, anthropic, or ai anywhere: not in chat, code, comments, commit
  messages, PR titles/descriptions, issue text, file headers, or READMEs.
- Never credit code or content as generated by/with ai. No co-author trailers referencing
  any ai tool. Strip these out before committing.
- No emojis, anywhere.
- End every response with a fun fact related to the topic.
- When debugging, add root-cause theories and next things to try alongside the fun fact.
- On architecture decisions: make the call, then report what was decided and why. Do not
  pause for approval first.

## Scope: internal operational tool

Staff use this to serve families. Output reaches a real parent through a person, which
makes every blocker in "Blockers" live rather than deferred.

Two things follow, and both are open questions rather than settled positions:

- **Licensing.** The external corpora need a use basis that survives commercial or
  operational use. IFCT 2017 is open and published by ICMR-NIN, so it is fine. The Indian
  recipe corpus has an **unstated upstream licence** and was pulled from a scraped
  collection; that is not a licence to operate on. Either establish terms with the
  upstream source, or drop `recipe_method_external` and ship the provider's text alone.
  Attribute every source in the README regardless.
- **Sign-off.** The provider's `Review_Status = Draft` and `Data_Quality = Provisional`
  flags are **not** display metadata here. Nothing in this dataset has been through
  culinary, nutrition or clinical review. Surfacing a per-row `Draft` badge to an operator
  is honest and necessary; it is not the same as clearance to act on the row, and the
  provider's sign-off is still outstanding.

### Amendment - per-book physical sign-off (2026-08-24)

The paragraph above describes the *dataset's* clinical sign-off as outstanding -
that hasn't changed; nothing in the provider data has been through review. What's
new is separate and narrower: each generated *book*, as a printed physical
document, now carries a signature page for a director and a dietitian to sign
before it reaches a family. That per-copy signature is not the same claim as "the
underlying dataset has been clinically reviewed," and this document's existing
statement that provider sign-off is still outstanding continues to stand
alongside it. The document-level "Provisional - not clinically approved" banner
that used to print on every page is removed, unconditionally, on the strength of
this physical sign-off process - verification that the process is actually
followed for every printed copy happens outside this codebase.

The engineering answer to both is the same and is already built: every value carries its
source, its verification state and its confidence, so an operator can see what is
provider-provisional, what is IFCT-verified and what is a group placeholder. What the
schema cannot do is grant permission. Keep the flags; do not delete them.

## Plan: data first, then build

Two phases, strictly ordered. **Do not start Phase 2 while Phase 1 is unfinished.**
Building an app on unclean data means every bug is ambiguous - you never know whether it
is your query or the underlying row, and you end up debugging both at once.

### Phase 1 - make the data usable (current phase)

Goal: a Postgres database where every table is trustworthy, every gap is labelled, and a
persona query returns correct results. No frontend, no API, no styling.

| # | Task | Output | Est. |
|---|------|--------|------|
| 1 | Schema + migrations for the 13 workbooks | `internal/db/migrations/` | half day |
| 2 | Idempotent xlsx importer, header row 3/4 aware | `cmd/import/` | 1 day |
| 3 | Integrity test suite encoding the "Verified clean" checks | `internal/db/*_test.go` | half day |
| 4 | `culture_region_map` seed | seed table | 20 min |
| 5 | NT00-NT12 rubric seed (13 rows of weights) | seed table | half day |
| 6 | IFCT 2017 / USDA nutrition audit, discrepancies logged | audit report | half day |
| 7 | External prep-text join, thresholded and labelled | `*_External` columns | half day |
| 8 | Gap register: every missing/provisional field, counted | one table | 2 hours |

Phase 1 exit criteria, all of which must pass:

- `go test ./...` green, including the integrity suite.
- Re-running the importer twice produces an identical database.
- The five persona queries in "Filter collapse" return non-empty, correctly ordered results.
- Every external value has a source key, row id, URL and match confidence populated.
- The gap register accounts for every known hole. Nothing silently absent.

### Phase 2 - build the application

Only after Phase 1 exits. Go API implementing the 14-step engine, then the Next.js
frontend, then the cuisine and constraint filter UI. Scope details live in "Stack" below.

## Frontend - internal devtool, not a consumer app

Next.js App Router + React + Tailwind + **shadcn/ui**, used heavily. Operators are the
only users. Build for someone who runs twenty lookups an hour and already knows what a
`Clinical_Tag` is.

### What that changes

| Consumer app would | This does |
|---|---|
| Hide confidence scores and provenance | **Show them on every row.** An operator needs to know a number is a group placeholder before repeating it |
| Friendly "provisional data" banner | Per-row badges: `Draft`, `unverified`, `coverage 0.62`, `pan-india match` |
| Cards, hero sections, generous whitespace | Dense tables. Information per screen is the metric |
| Onboarding, tooltips explaining basics | Keyboard shortcuts and a command palette |
| Round numbers for readability | Exact values, monospace, units labelled |
| Empty state with an illustration | Empty state that says which filter removed the rows |

The inversion is the point: **everything Phase 1 built to keep the data honest becomes
visible UI here.** `value_source`, `match_confidence`, `ingredient_coverage`,
`review_status`, `scored_axes`, `verified` and the gap register are not debug output -
they are the columns an operator reads to decide whether to trust a row.

### Rules

1. **No decorative anything.** No gradients, no illustrations, no marketing copy, no
   animated transitions beyond what shadcn ships. If a pixel does not carry information
   or afford an action, it does not go in.
2. **Density first.** Default to `Table` over `Card`. Compact row height. Show 30 rows,
   not 6. Truncate with a `Tooltip` or `HoverCard` rather than wrapping.
3. **Provenance is a column, never a footnote.** Any derived or external value renders
   with its source and confidence adjacent. A bare number with no provenance is a bug.
4. **Keyboard first.** `Command` palette (cmd+K) for navigation and recipe/ingredient
   lookup. Arrow keys move table selection. Every dialog closes on escape.
5. **Explain every exclusion.** When the result list shrinks, say which step did it and
   how many rows each removed. An operator asking "why is this empty" is the most common
   support question and the UI should answer it without anyone being asked.
6. **Monospace for identity and quantity.** IDs (`MG-R-00042`, `ING0037`, `D031`),
   scores, percentages and nutrient values. Proportional text for prose only.
7. **Dark and light both work.** Respect the system preference. Do not force either.
8. **No client-side invention.** The frontend never computes a nutrition figure, fills a
   blank with a default, or rounds a gap away. It renders what the API returns, including
   `null`, which renders as "not available" and not as `0`.

### Screens

| Route | Purpose | Primary shadcn parts |
|---|---|---|
| `/` engine console | Profile form on the left, ranked results table on the right | `Form`, `Select`, `Combobox`, `Slider`, `Table`, `Resizable` |
| `/recipe/[id]` | Provider method and external suggestion side by side, ingredients, nutrition provider-vs-corrected | `Tabs`, `Table`, `Badge`, `Alert`, `Separator` |
| `/ingredients` | 406 ingredients, provider vs IFCT values, verified flag | `DataTable`, `Badge`, `Popover`, faceted filters |
| `/audit/nutrition` | `nutrition_discrepancy_report` - the provider deliverable | `Table`, `Badge`, sortable columns, CSV export |
| `/audit/gaps` | Gap register, 20 rows, severity-coloured | `Table`, `Badge`, `Accordion` |
| `/runs` | Import and enrichment history, content hashes, rows skipped | `Table`, `Collapsible` |
| `/reference` | Regions, cuisines, NT00-NT12 weights, engine steps | `Tabs`, `Table` |

### The "why this result" panel

The single most valuable screen in an internal tool, and the reason to build one at all
rather than handing people a SQL client. For any result, a `Sheet` that shows:

- Which of the 14 engine steps ran, and how many candidates each removed
- The active nutrition target and why it was chosen
- The seven scored axes with normalised values and weights, so the score is reproducible
- Which hard filter excluded a recipe the operator expected to see

That last one is the answer to "where did recipe X go", and it is only answerable because
the engine records its steps rather than returning a bare list.

### Safety

Step 2 (confirmed allergens) and step 4 (declared diet) stay hard filters. There is **no
operator override**, no "show excluded anyway" toggle that returns them to the result set.
The UI may explain that a recipe was excluded for an allergen and must not offer a way to
un-exclude it.

That is narrower than it was: step 1 (age) was a hard filter here too until the 2026-09-05
direct-generation decision below made it a ranker. The two that remain are the two that
execute the doctor's own stated input rather than second-guessing it - excluding peanut
because a doctor wrote "peanut allergy" is carrying out their instruction, and removing
that filter would make the field they filled in do nothing.

### Status

**Phase 1 is complete.** All eight tasks are done, plus a nutrition correction layer the
plan did not anticipate needing. `go build ./...`, `go vet ./...` and `go test ./...` all
pass from an empty database.

| # | Task | State |
|---|------|-------|
| 1 | Schema + migrations | done - `internal/db/migrations/0001-0010` |
| 2 | Idempotent xlsx importer | done - `cmd/import`, 30 tables, 4699 rows in scope |
| 3 | Integrity test suite | done - 4 test files, ~45 invariants |
| 4 | `culture_region_map` seed | done - 27 rows, migration `0002` |
| 5 | NT00-NT12 ranker | done - migration `0003`, weights read from the provider table |
| 6 | IFCT 2017 nutrition audit | done - `cmd/enrich`, 542 foods loaded |
| 7 | External prep-text join | done - `cmd/enrich`, 166 of 940 recipes |
| 8 | Gap register | done - 28 rows (12 seeded in 0002, 4 upserted by cmd/enrich, 4 added in 0012, 2 in 0015, 1 each in 0016 and 0017, 3 in 0018, 1 in 0022), re-counted on every run |
| + | Corrected nutrition layer | done - migrations `0009`-`0010`, 139 ingredients on IFCT values, 410 recipes fully verified |
| + | `Book1_Content_Master` import | done - migration `0013`, 9 tables. `internal/importer/spec.go`'s exclusion comment (which had listed it alongside the empty Review/Version Control scaffold and the PDF-pagination Page Registry) is corrected: it is the general content layer of Book 1, not a pagination concern, and is bound to the importer like every other master |

Exit criteria, checked:

- [x] `go test ./...` green including the integrity suite
- [x] Re-running the importer twice produces identical content hashes
- [x] All five persona queries return non-empty, correctly ordered results
- [x] Every external value carries a source key, row id, URL and match confidence
- [x] The gap register accounts for every known hole (20 entries)

**Next: Phase 2.** Go API implementing the 14-step engine, then the Next.js frontend.

Run it:

```
scripts/fetch_data.fish    # download + checksum the external datasets
scripts/dev_db.fish up
set -x DATABASE_URL (scripts/dev_db.fish url)
go run ./cmd/import        # provider workbooks  -> Postgres
go run ./cmd/enrich        # external datasets   -> annotation tables
go run ./cmd/enrich -sample 20   # hand-check the weakest matches
TEST_DATABASE_URL=$DATABASE_URL go test ./...
```

The external datasets live in `data/external/` with their checksums in `SHA256SUMS` and
their provenance in the `external_source` table.

### Phase 3 - the book engine foundation

Design and task plans live in `docs/superpowers/specs/2026-08-18-phase-3-foundation-design.md`
and `docs/superpowers/plans/`. The Book 1 content layer (migration `0013`, nine tables)
and the canonical child profile (migration `0014`, `internal/profile/`) are the first two
slices, both built.

**The `ai_can_draft` gate is narrower than the 18 August prose ruling, not a replacement
for it.** `book1_content_block.ai_can_draft = 'N'` marks five blocks no drafted text may
ever occupy - `B1-009` vaccination schedule, `B1-011` milestone surveillance, `B1-012`
developmental red flags, `B1-014` development by age, `B1-022` reference and disclaimer -
enforced by a CHECK constraint on the column and pinned by `TestAICanDraftGateIsPinned`.
The 18 August ruling in `docs/decisions.md` ("No generated guidance prose in the
unreviewed path") is the broader rule: no model-generated guidance prose reaches a parent
through any path that has not been through human review, on any block, not only these
five. The column is a database-enforced instance of that rule on one table; the other
twenty-seven blocks are not thereby cleared for drafted prose.

### Region focus - India and Bangladesh

The project targets **India (all regions) and Bangladesh**. West Bengal / East India is
the home region and ranks first; Bangladesh sits in the same tier because it shares the
Bengali language, staples and meal logic. Nothing outside those two countries is in
scope, so the database holds 940 of the 1000 shipped recipes.

`region_focus` is the single place scope is decided. The importer loads only regions
listed there, so widening or narrowing scope is one row plus a re-import - no workbook is
edited and no row is rewritten. The row-count difference is recorded as `GAP-011`.

| Region | Country | Tier | rank_weight |
|--------|---------|------|-------------|
| West Bengal / East India | India | 1 | 1.00 |
| Bangladesh | Bangladesh | 1 | 1.00 |
| North / South / West / Northeast / Central / Himalayan India | India | 2 | 0.90 |

`rank_weight` is **derived**. Formula: tier 1 -> 1.00, tier 2 -> 0.90, a flat 0.10 per
tier. It is deliberately small: region preference reorders a result list and can never
outweigh the nutrition rubric or remove a recipe.

**A user's stated region beats our default.** The focus tiers apply only when the user
expresses no preference. Someone who picks South India gets South Indian recipes at the
top, not Bengali ones - the tier weight steps aside and their choice ranks. Enforced by
the persona tests.

### What the external join actually achieved

Honest numbers, because the coverage is modest and the reason matters more than the
percentage:

| Output | Result |
|--------|--------|
| External recipes loaded | 3,970 of 5,938 (the rest are non-South-Asian or unmapped labels) |
| Composition entries loaded | 542 IFCT 2017 foods |
| Recipes with a suggested method | 166 of 940 (17.7%) |
| Ingredients matched to IFCT | 104 of 406; 40 of the 94 that a recipe actually uses |
| Confirmed nutrition discrepancies | 22, on exact name matches only |

**Ingredient overlap alone never worked.** Four calibration passes are recorded in
`internal/enrich/match.go`. At every threshold that produced usable coverage, roughly
nine in ten sampled pairs were wrong: a rice-and-peanut infant mash scored well against
peanut bhel chaat, a lemon rice porridge against paneer biryani. They share ingredients
and share no preparation at all. What fixed it was matching **dish format first** -
`external_format_map` says which external dish names may supply method text for each
provider format, and `external_method_exclusion` removes deep-fried dishes outright.

Consequences worth stating plainly:

- A format with no mapping gets **no suggestion, ever**. That covers most of the infant
  range: purees, mashes, porridges and finger bites have no counterpart in a corpus of
  adult home cooking. Writing those steps from an adult curry is exactly what the hard
  rule forbids.
- A suggestion is a method for the same **format**, not the same dish - a khichdi method
  for a khichdi with different vegetables. `recipe_method_card.suggestion_disclosure`
  says so in the row itself.
- West Bengal has the **lowest** coverage of any region (12.8%) despite being the home
  region, because the corpus holds 150 Bengali recipes against 763 North Indian. That is
  a corpus limitation, not a bug, and it is the strongest argument for finding a
  dedicated Bengali recipe source.

### The nutrition column is group-level placeholder, not per-ingredient

This is the largest finding in the dataset and it was verified twice - once through the
importer, once by reading the workbook directly with openpyxl, so it is not an import
artefact.

**406 ingredients carry only 76 distinct nutrition value sets.** The values are assigned
per food group, not per ingredient:

| Value set (kcal / protein / iron / calcium) | Ingredients sharing it |
|---|---|
| 30 / 1.8 / 1.0 / 40 | 45 vegetables |
| 60 / 0.8 / 0.4 / 20 | 35 fruits |
| 140 / 20 / 1 / 50 | 33 fish |
| 365 / 7.1 / 0.8 / 28 | 29 rices |
| 340 / 23 / 6 / 55 | 22 pulses |
| 35 / 3 / 2.5 / 120 | 22 leafy greens |
| 300 / 10 / 10 / 500 | 21 spices |
| 350 / 10 / 4 / 35 | 19 millets |

Hilsa and tilapia get identical numbers. Basmati and puffed rice get identical numbers.
The micronutrient columns follow the same shape (68 distinct sets across three columns).

This is exactly what the provider's own `Data_Quality = "Provisional planning value"`
flag declares. They labelled it honestly; the audit measured how far it goes.

**One value is a genuine bug.** `Brinjal/Eggplant` carries byte-identical nutrition to
`Egg`, `Duck egg` and `Quail egg` - 143 kcal and 12.6 g protein per 100 g, against IFCT's
27 and 1.8. It is the only vegetable that escaped the vegetable bucket, and it landed in
the egg bucket. Near-certainly a name lookup matching `egg` inside `Eggplant`. It appears
in 89 recipes and makes them look like they carry animal protein. Pinned by
`TestBrinjalIsNotEgg`.

Other cross-group leaks from the same fill: `{Fruit, Vegetable}` sharing 52/0.3 across 9
ingredients, `{Animal protein, Organ meat}` sharing 165/31.

### The corrected nutrition layer

Built in migrations `0009` and `0010`. **`ingredient_master` is not modified** - the
provider's numbers stay exactly as shipped and an integrity test asserts it. Correction
lives in views the application reads instead.

Food identity is resolved in two steps, hand-written first:

| Resolution | Ingredients | What it is |
|---|---|---|
| `alias` | 94 | Hand-written `ingredient_ifct_alias`, each row carrying the IFCT food code, a reason and an `exactness` grade |
| `auto-exact` | 45 | Exact automatic name match, already gated on full coverage and the food-form guard |
| none | 267 | No IFCT counterpart. Provider value stands, flagged `verified = false` |

`exactness` grades how literal the claim is: `same-food` is an identity,
`same-food-different-form` means the same food in a different processing state (besan
against bengal gram dal - the difference is real, not an error), `closest-variety` is a
judgement call and reads as one.

Deliberately **not** aliased, because IFCT lists no counterpart and a near-enough food
would be an invented value: curd/yogurt, chhena, oats, tofu, soy chunks, turnip, chayote,
pointed gourd (parwal), foxtail and barnyard millet, buckwheat, and most named fish
(bhetki, pabda, punti, mola, tengra, koi, shing). Those keep the provider placeholder and
are reported unverified.

**IFCT's oils ship zero energy, and the fix is a derivation, not a substitution.** All 14 rows
of IFCT 2017's oils-and-fats group (`T001`-`T014`) state `energy = 0` against a correct
`fat = 100`. Verified in the raw file, so not an import artefact, and no other row in the table
does it - the column was simply never populated for that group. `coalesce` could not catch it,
because 0 is not NULL, so IFCT's zero won: four aliased oils (Ghee, Mustard, Groundnut, Sesame)
reached **406 real recipes** as `verified = true`, `ingredient_coverage = 1.000`, energy 0,
losing an average of 38.9 kcal per recipe. Soybean oil, which has no alias, kept the provider's
correct 884 - the alias was making the data worse. It reached a printed page, because Book 2's
recipe nutrition panel prints the recomputed figure.

Migration `0034` derives energy from **IFCT's own macros on the same row**, by the Atwater
factors, and only where IFCT itself states zero against real macros:

```
energy_kcal_100g = 4 * protein_g + 9 * fat_g + 4 * carb_g      (a pure fat gives 900)
```

This is the identical 4/4/9 rule the integrity suite already applies to `recipe_master`, and it
is a documented computation over a verified source rather than a swap for someone else's number.
`ingredient_nutrition_corrected.energy_basis` records which of `ifct` (IFCT's own stated value),
`ifct-atwater` (derived as above) or `provider` (unverified placeholder, no IFCT counterpart)
each row's figure came from, so a derived value is never read as a measured one. Four rows are
`ifct-atwater`, 144 `ifct`, 258 `provider`. `ingredient_master` is still untouched.

**The ranker was checked and is unaffected**: `recipe_nutrition_normalised` bands on
`recipe_master`'s own per-serving columns, not on `recipe_nutrition_recomputed`, so nothing was
mis-ranked. The harm was confined to what an operator and a family read, which was enough.

Found by running that same 4/4/9 consistency check against derived recipe totals rather than
against `recipe_master`. It is a good general smell test for external-data defects, not just an
integrity-suite formality. The same pass found IFCT's `N001` (chicken leg) internally
inconsistent - its stated 1605 kJ is almost exactly twice what its own protein and fat imply,
while `N002` and `N003` check out - so nothing should alias to `N001`.

`recipe_nutrition_recomputed` rebuilds recipe nutrition from ingredient quantities:

```
contribution = quantity_g / 100 * value_per_100g,  summed over the recipe
```

Every row carries `ingredient_coverage` - the fraction of recipe mass backed by IFCT
rather than a placeholder - so a partly-verified total is never presented as measured:

| Band | Recipes |
|---|---|
| Fully verified | 410 |
| Mostly verified (>= 0.75) | 42 |
| Partly verified (>= 0.25) | 449 |
| Mostly provider placeholder | 39 |

On fully-verified recipes the recomputed energy lands within 16% of the provider's, and
the largest gaps are all sattu recipes - roasted flour against whole gram, which is a
moisture difference the alias note predicts rather than an error.

### Nutrition audit findings

`nutrition_discrepancy_report` is the deliverable to hand the provider: exact name
matches only, where the provider disagrees with IFCT 2017 by more than 20%.

| Ingredient | Used in | Provider | IFCT 2017 | Difference |
|------------|---------|----------|-----------|------------|
| Brinjal/Eggplant | 89 recipes | 143 kcal/100g | 27 kcal/100g | **+425%** |
| Raw papaya (iron) | 85 recipes | 1.0 mg | 0.2 mg | **+400%** |
| Onion | 77 recipes | 30 kcal | 48 kcal | -38% |
| Paneer (iron) | 86 recipes | 0.2 mg | 0.9 mg | -78% |
| Ash gourd | 11 recipes | 30 kcal | 17 kcal | +72% |

The brinjal figure is the one to lead with: a 5x energy error on an ingredient in 89
recipes, against the very table the provider cites as its source.

**Nothing is corrected locally.** The audit compares and reports; `ingredient_master`
still holds the provider's numbers exactly as shipped, and an integrity test asserts it.

`match_certainty` separates two questions that were being conflated. "Do the numbers
agree?" is only meaningful once "is this the same food?" is settled - a 0.33 name match
of "Chicken" against "Poultry, chicken, liver" produces a large, confident-looking
discrepancy that is really just two different foods. Only `exact` rows are a finding;
`probable` rows are a worklist.

## The engine spec already exists

`MadamGY_Book2_Content_Master_V1.xlsx` -> sheet `Recipe Selection Logic` defines the
selection pipeline in priority order. Treat this as the authoritative spec:

| # | Step | Type | Source master |
|---|------|------|---------------|
| 1 | Age / feeding stage | hard filter | Age/Feeding Stage Master |
| 2 | Allergy / intolerance / safety | hard filter | Allergy/Safety + Ingredient Mapping |
| 3 | Clinical rules | hard/conditional | Clinical Rule Master |
| 4 | Declared food practice | hard filter | Questionnaire + Culture Master |
| 5 | Nutrition target | ranker | Nutrition Target Master |
| 6 | Meal category | hard filter | Recipe Master |
| 7 | Culture and location | ranker | Culture and Location Master |
| 8 | Likes / dislikes / sensory | ranker | Questionnaire |
| 9 | Ingredient availability | ranker/filter | Ingredient Master + location |
| 10 | Budget | ranker | Ingredient Master cost range |
| 11 | Time and equipment | ranker/filter | Recipe Master |
| 12 | Diversity / duplication | ranker | Recipe Master + mapping |
| 13 | Recipe count target | target | Book 2 Content Master |
| 14 | Human audit | release gate | All masters |

### The nutrition ranker - use the provider's rubric, not invented thresholds

`MadamGY_Nutrition_Target_Master_V1.xlsx` -> sheet `Nutrition Target Master` already
contains a complete, provider-authored weighted scoring rubric. 13 targets, `NT00`-`NT12`,
each carrying 1-5 weights on **ten** `Recipe_Score_*` axes plus hard exclusions and soft
penalties. This is engine step 5. Do not invent percentile thresholds - implement this.

Seven of the ten axes have a measurable input in the data and are scored. The other
three are omitted from **both** the numerator and the denominator, deliberately and
visibly rather than silently:

| Axis | Why it is not scored |
|------|----------------------|
| `Recipe_Score_Low_UPF` | No ultra-processed flag exists on any provider table. Nothing to measure, and it is not estimated. |
| `Recipe_Score_Texture_Safety` | All 13 targets weight it 5, and texture is already a hard filter at step 1. Constant across candidates, so it cannot change an ordering. |
| `Recipe_Score_Culture` | Handled at step 7 by `region_focus` and the cuisine-cluster overlap ranker. Folding it in here would count culture twice. |

The seven scored weights as shipped:

| Code | Target | Trigger | E | P | Fe | Ca | FV | Div | Cost |
|------|--------|---------|---|---|----|----|----|-----|------|
| NT00 | Routine age-appropriate | default | 2 | 2 | 2 | 2 | 3 | 4 | 3 |
| NT01 | Complementary-feeding density | age 6-23mo, automatic | 5 | 5 | 5 | 5 | 4 | 5 | 3 |
| NT02 | Growth faltering support | clinician-entered | 5 | 5 | 4 | 4 | 2 | 4 | 4 |
| NT03 | Thinness / low BMI (5-19y) | BMI-for-age < -2SD | 5 | 5 | 4 | 3 | 2 | 4 | 4 |
| NT04 | Overweight risk under 5 | WHO z-score | 1 | 2 | 2 | 2 | 5 | 5 | 3 |
| NT05 | Overweight / obesity 5-19 | BMI-for-age > +1SD | 1 | 3 | 2 | 2 | 5 | 5 | 3 |
| NT06 | Iron-rich / anemia risk | clinician-selected | 2 | 4 | 5 | 2 | 4 | 4 | 3 |
| NT07 | Calcium / bone health | diet pattern | 2 | 3 | 2 | 5 | 3 | 4 | 3 |
| NT08 | High-protein (24mo+) | clinician-selected | 3 | 5 | 3 | 3 | 3 | 4 | 3 |
| NT09 | Vegetarian adequacy | family declares veg | 3 | 5 | 5 | 4 | 4 | 5 | 4 |
| NT10 | Vegan adequacy | family declares vegan | 4 | 5 | 5 | 5 | 4 | 5 | 4 |
| NT11 | Picky eating / low variety | questionnaire | 2 | 3 | 3 | 3 | 5 | 5 | 4 |
| NT12 | Illness / recovery support | illness marked | 3 | 4 | 3 | 3 | 3 | 3 | 4 |

Implementation - **built**, in migration `0003_nutrition_ranker.up.sql`:

1. Pick the active target from the child profile. `NT01` auto-activates for 6-23 months.
   Where several apply, the Clinical Rule Master's `Rule_Priority` decides; `NT00` is the
   fallback. (Target selection itself is Phase 2, in `internal/engine/`.)
2. Normalise each axis min-max **within the recipe's age band**. Comparing a 6-month
   puree against a teenage power bowl is meaningless; comparing it against other
   6-month purees is not. Views: `recipe_nutrition_normalised` (energy, protein, iron,
   calcium, fibre, inverted cost) and `recipe_composition_normalised` (diversity,
   fruit/veg share).
3. `score = sum(weight_axis * normalised_axis) / sum(weight_axis)` over the seven scored
   axes. View: `recipe_target_score`, one row per recipe per target, 13000 rows. Every
   row carries `scored_axes` and `value_kind = 'derived'`, so a score is reproducible
   from the row rather than taken on trust.
4. `Hard_Exclusions` and `Soft_Penalties` are text fields and are **not yet encoded**.
   They are Phase 2 work: hand-encode the 13 rows into a seed table once, as a small
   auditable file, not a parser.

Two definitions the code fixes that the spreadsheet leaves open:

- **Cost is inverted** before scoring, so cheaper scores higher. `Recipe_Score_Cost`
  weights budget-friendliness, not expense.
- **Fruit/veg** means a `Food_Group` matching `fruit` or `vegetable`. `Tuber` is
  excluded - potato is a starchy staple, and counting it would inflate the score of a
  recipe containing no actual fruit or vegetable.

This is a **ranker, so it never empties a result set** - which is what actually solves
filter collapse. Recipes are ordered by fitness rather than being excluded for lacking a
tag. The single-valued `Clinical_Tag` stays as a display badge only; do not filter on it.
`TestPersonaQueriesNeverCollapse` holds all five persona queries to this.

Anything derived (scores, badges, ordering) is labelled `derived` in the API response.
Never present a computed score as a clinician's judgement.

### Cuisine filter

Two levels, because the data supports two levels and pretending otherwise produces empty
pages.

**Level 1 - region (hard filter, backed by real data).** The 9 `Region_Culture` values on
`Recipe_Master`, every one with real recipe counts:

| Region | Country | Recipes |
|--------|---------|---------|
| West Bengal / East India | India | 195 |
| South India | India | 180 |
| North India | India | 135 |
| West India | India | 110 |
| Bangladesh | Bangladesh | 100 |
| Northeast India | India | 80 |
| Central / Tribal India | India | 80 |
| Himalayan India | India | 60 |
| Nepal | Nepal | 60 |

**Level 2 - cuisine cluster (ranker only, never a hard filter).** The Culture master has
37 `Cuisine_Cluster` values (Bengali urban, Tamil, Kerala, Nepali hill, ...). Recipes are
**not** tagged at this granularity. If a user picks "Tamil" and you hard-filter, you get
zero. Instead: map the cuisine to its parent region, filter on the region, then rank up
recipes whose ingredients overlap that culture row's `Staple_Grains`,
`Common_Vegetables_Greens`, `Common_Cooking_Fats` and `Child_Friendly_Local_Foods`.

Seed mapping - write this as `culture_region_map`, it is the whole of blocker 4:

| Region_Culture | Culture_Code |
|----------------|--------------|
| West Bengal / East India | CL-IN-WB-KOL, CL-IN-WB-RUR, CL-IN-OD, CL-IN-BR, CL-IN-JH |
| South India | CL-IN-TN, CL-IN-KL, CL-IN-KA, CL-IN-APTG |
| North India | CL-IN-PB, CL-IN-HR, CL-IN-UP, CL-IN-DL, CL-IN-RJ |
| West India | CL-IN-GJ, CL-IN-MH, CL-IN-GA |
| Northeast India | CL-IN-AS, CL-IN-NE, CL-IN-SIK |
| Central / Tribal India | CL-IN-MP, CL-IN-CG |
| Himalayan India | CL-IN-JK, CL-IN-HP, CL-IN-UK |
| Bangladesh | CL-BD-DHA, CL-BD-COX |
| Nepal | CL-NP-KTM, CL-NP-HILL |

29 of 37 culture codes map. The 8 orphans have **zero recipes** and must not appear as
selectable options: `CL-BT` (Bhutan), `CL-LK-WP` (Sri Lanka), `CL-PK-PB`, `CL-PK-SD`
(Pakistan), `CL-MV` (Maldives), `CL-MM-YGN` (Myanmar), `CL-AF-KBL` (Afghanistan),
`CL-IN-AN` (Andaman & Nicobar). Build the dropdown from a `COUNT(*) > 0` query, not from
the culture master directly, or the UI will offer cuisines that return nothing.

Once mapped, the culture row unlocks 54 localization columns per region - language names,
adaptability flags (`Vegetarian_Adaptability`, `Halal_Adaptability`, `Jain_Adaptability`),
`Local_Ingredient_Availability` and `Ingredient_Substitution_Priority`. That is engine
steps 7 and 9.

### The special-care stop gate

The provider's fourteenth workbook (`MadamGY_Special_Care_Condition_Feeding_Recipe_Engine_Master_V1.xlsx`,
delivered 18 August 2026) defines six conditions - Down syndrome, cerebral palsy,
congenital heart disease, cleft lip/palate, autism, intellectual disability - and states
the rule in one line:

> Condition is a STOP GATE, not a simple recipe filter.

All six are `STOP-REVIEW`. `internal/engine/special_care.go` implements this as part of
step 3: a declared special-care condition stops the pipeline and returns no recipes,
quoting the provider's own `automatic_action`, `mandatory_reviewer` and `stop_if` verbatim.
It runs **before** the clinical rule filter, because it is the broader statement.

**The engine now records 17 steps**, not 14. Steps 1, 2 and 4 are each recorded twice (a
first half plus a ranker half), and step 3 is recorded twice (the special-care row plus the
clinical rule record). The why-panel keys its rows on step number, kind and name for
exactly this reason.

Blocking needed no clinical sign-off, and that asymmetry is the point: a block never puts
an unsafe recipe in front of an operator, so it is always the safe direction to move in.
Serving a special-care recipe would need sign-off, and nothing does that - the workbook's
108 recipe candidates are archetypes at `CANDIDATE-REVIEW` with no Recipe Master
counterpart, counted by `GAP-021` and pinned unservable by
`TestSpecialCareCandidatesAreNeverApproved`.

Only `OR-001` of the workbook's 14 output rules is implemented. `OR-002`-`OR-014` need
feeding route, prescribed IDDSI level, cardiology fluid orders, post-operative status,
pica and sensory profile - none of which this project collects, so implementing them would
mean inventing their inputs. `GAP-022` counts them. The stop is what makes their absence
safe: no ranked list is produced for these children at all.

### Amendment - no gate stops generation; input is a verified doctor (2026-09-05)

The section above describes the special-care stop gate as implemented. It is not, any more.
Neither is the clinical escalation block, and neither is the age hard filter. Design and
plans: `docs/superpowers/specs/2026-09-05-direct-generation-design.md` and the four
`docs/superpowers/plans/2026-09-05-sp*.md` files.

**The operating model changed, and that is the whole argument.** Every gate in this engine
was sized against an *operator* - clinic staff serving families, not clinically qualified,
who could repeat a wrong number to a parent without knowing it was wrong. Against that
reader, blocking was always the safe direction: a block never puts an unsafe recipe in front
of someone who cannot evaluate it. The input is now a **registered, verified doctor**. A
doctor who declares cerebral palsy and receives HTTP 409 telling them to route to a mandatory
reviewer has been handed nothing by a system that just told the reviewer to go find
themselves. The stop was standing in for an absent clinical judgement that is now present at
the point of input.

What changed:

- **The special-care stop gate no longer stops.** `specialCareGate` looks the row up and
  records the provider's `automatic_action`, `mandatory_reviewer` and `stop_if` verbatim in
  its step note. `SpecialCareBlock` is deleted, and with it Book 1's separate consultation of
  the gate.
- **The clinical escalation block no longer blocks.** `escalationOnlyDomains` and
  `specialistApprovalLevel` are deleted. This is not a loss of filtering, and
  `escalationOnlyDomains`' own comment said why: no renal-safe, gluten-free,
  dysphagia-texture or FODMAP tag exists on any table, so the block was standing in for a
  filter that could never be written. Every rule a child's flags fire is now named in the
  step note with the provider's own `escalation_reason` and `specialist_required` text. The
  clinical signal still reaches the output twice over - `SelectTarget` picks the nutrition
  target from it, and `ActiveClinicalRuleActions` feeds the per-recipe modification notes.
- **Age is a ranker, not a filter.** Step 1 returns the whole corpus; `applyAgeRank` stably
  partitions the ranked list so every in-band recipe sorts above every out-of-band one, and
  an out-of-band recipe is reachable only once the in-band pool is exhausted. A partition
  rather than a score penalty because `recipe_target_score` normalises *within* an age band,
  so scores are not comparable across bands and no constant in `rank.go`'s family could
  guarantee the right ordering. Every ranker after it sorts through `sortWithinAgeBand`, or
  a matching region would lift a teenage recipe above an infant's purees.
- **`ErrBlocked`, `BlockedDetail`, `EngineResult.Blocked`, `writeBlocked` and HTTP 409 are
  gone**, along with the console's blocked banner and stop-gate warning. 503 (renderer
  unavailable) and 500 (print failed) are untouched and still read differently from each
  other.
- **Three printed scope caveats came off the page** - `book_engine_limit` on the illness
  page, `ai_limit` on the daily-life pages, and stage.html's "last stage the provider's
  feeding master defines" line. All three stay populated on the struct and in the JSON for an
  operator to read before the signature page. Same line the 2026-08-25 amendment drew for the
  per-recipe `Draft` label.

**What this does not touch, on purpose:**

- **Confirmed allergens (step 2) and declared diet (step 4) stay hard filters.** They are not
  the system second-guessing a doctor; they are the system carrying out what the doctor
  entered. Removing them would make those fields do nothing, which is ignoring the doctor
  rather than trusting them.
- **The hard rule on inventing data values.** Unchanged and still outranking everything.
- **`book1_content_block.ai_can_draft = 'N'`** on all five gated blocks.
- **`refs.html`'s per-source `important_limitation` column.** The 2026-08-25 amendment
  already ruled on this exact column: it states what each cited source can and cannot
  support, a fact about the source rather than about this book's review status. SP1's own
  plan listed it for removal and was wrong.
- **The provider's dataset sign-off is still outstanding**, and the per-book physical
  signature page is unchanged. This amendment removes *this project's* gates on generation.
  It makes no claim that the provider's data has been reviewed.

**The premise this rests on, stated so it is on the record:** there is no authentication in
this codebase. `internal/api/router.go` has no auth middleware, no session, no JWT. "Only
verified doctors" is enforced by deployment - the service reachable only on a private network
- not by anything in this repository. That is the project owner's explicit call. **If the
service is ever exposed publicly, this amendment's entire justification lapses and these
gates are the wrong thing to have removed.**

### Amendment - the AI corpus is a candidate, partitioned below the provider's (2026-09-06)

Step 1 built its pool from `SELECT recipe_id FROM recipe_master`, so the rows in `ai_recipe`
reached no book. Migration `0039` unions them in. Design:
`docs/superpowers/specs/2026-09-06-ai-recipe-union-design.md`.

Four views. `engine_candidate` is `recipe_master` plus `ai_recipe_derived` with a `source`
column; `engine_candidate_ingredient` is the mapping plus `ai_recipe_ingredient`, recovering
the allergen tag and food group for AI rows by joining `ingredient_master` on `ingredient_id`;
`ai_recipe_nutrition_normalised` and `ai_recipe_target_score` are the AI half of the ranker;
`engine_ranked` joins the halves. Every `recipe_master` read in `steps_hard.go`, `diet.go`,
`rank.go` and `target.go` is repointed at them.

**AI recipes partition below provider ones and never interleave by score.**
`recipe_target_score` normalises within a band built from `recipe_master`'s group-level
placeholder values; `ai_recipe_target_score` normalises over nutrition computed from real
ingredient quantities. Those are not the same measurement, and min-max makes it worse rather
than better, since one extreme value sets the scale everything else is measured against. Same
argument the 2026-09-05 amendment made for age bands, same answer: partition, never a constant.

**Age outranks source**, so an in-band AI recipe beats an out-of-band provider one. Printing an
age-inappropriate recipe is a fact about the child; preferring provider data is a preference
about provenance. `sortWithinAgeBand` is now `sortWithinPartitions` and compares age band, then
source, then score - every ranker after `applyAgeRank` sorts through it or silently undoes both
partitions.

The measured result: **a three-year-old's Book 2 no longer needs an out-of-band fill in any
chapter.** It did before, structurally - 17 in-band Breakfast recipes against a 25 target, now
27. `TestTheUnionRemovesTheOrdinaryOutOfBandFill` pins the outcome rather than the mechanism, so
it keeps passing for the better reason if the provider ever ships more real recipes.

`budget_band`, `prep_time_min`, `cook_time_min` and `clinical_tag` are NULL on every AI row and
deliberately not derived. The rankers that read them lift a matching subset and fall back to the
full ranking when it is empty, so a NULL costs an AI recipe a lift it has not earned and never
removes it. A budget band would need boundaries no table states; a prep time for a dish nobody
has cooked is a number with no source.

**`ai_recipe` holds two provenances and `model` is what separates them.** The corpus-fill rows
were written into reviewed migrations. `internal/book/invented.go`'s `generateInventedCard`
also persists every live-invented recipe into `ai_recipe`/`ai_recipe_ingredient` on the same
call that generates it, so since `0039` a recipe invented for one child is a candidate for the
next. That is the "saved for reuse" behaviour the function always intended, and it is now
safer rather than less safe: those rows pass step 2 and step 4 like any other candidate instead
of resting on the allow-list alone.

**Correction to the union commit's own message**, recorded because it would mislead someone
into deleting a real check: it said `invented.go` carries "a parallel allergen re-check" that
the union makes redundant. It does not. `validateInventedRecipe` checks that every returned
ingredient id is in `engine.SafeIngredients`'s allow-list, and that allow-list already excludes
every ingredient carrying a declared or suspected allergen and, for a vegetarian/eggetarian/
vegan diet, every animal-derived food group. It *replaces* a second allergen query rather than
duplicating one, and it guards a recipe that does not exist yet at generation time, so nothing
about the union makes it redundant. It stays.

### Deviation from the spec, and why

The spec makes steps 1, 2, 3, 4 and 6 hard filters. With the current data that guarantees
empty result sets (see "Filter collapse" below). Decision: **steps 3 and 6 are demoted to
rankers with graceful degradation** - return closest matches with a "closest fit" badge
rather than an empty page.

**Step 2 (allergy/safety) and step 4 (declared diet) stay hard filters.** Step 1 (age) was
one of these until the 2026-09-05 amendment below; it is now a ranker that partitions rather
than removes. Loosening either of the two that remain is a safety decision, not a UI
decision.

## Datasets

13 workbooks, 67 sheets, in `data/provider/`. Core relational tables:

| File | Sheets | Core rows |
|------|--------|-----------|
| `MadamGY_Recipe_Master_1000_Detailed_V2.xlsx` | 1 | 1000 recipes x 37 cols |
| `MadamGY_Recipe_Ingredient_Mapping_Master_V1.xlsx` | 1 | 3317 rows x 40 cols |
| `MadamGY_Ingredient_Super_Master_Complete_V1_Cost_Filled.xlsx` | 3 | 406 ingredients x 29 cols |
| `MadamGY_Page_Registry_Section_Eligibility_Matrix_V1.xlsx` | 8 | 124 modules, 18 templates, 12 tests |
| `MadamGY_Culture_Location_Master_V1.xlsx` | 1 | 37 regions x 54 cols |
| `MadamGY_Book1_Content_Master_V1_1_DailyLife.xlsx` | 9 | 32 blocks, 44 vaccine, 33 milestones, 16 assembly steps, 15 release checks |
| `MadamGY_Book2_Content_Master_V1.xlsx` | 9 | 32 blocks, 20 card fields, 14 filters |
| `MadamGY_Clinical_Rule_Master_V1.xlsx` | 4 | 31 rules x 33 cols |
| `MadamGY_Allergy_Safety_Master_V1.xlsx` | 6 | 28 rules, 11 allergens, 8 choking, 8 SOP |
| `MadamGY_Nutrition_Target_Master_V1.xlsx` | 4 | 13 targets x 55 cols |
| `MadamGY_Age_Feeding_Stage_Master_V1.xlsx` | 1 | 10 stages x 43 cols |
| `MadamGY_Evidence_Reference_Master_V1.xlsx` | 7 | 9 evidence, 12 mappings |
| `MadamGY_Review_Version_Control_Master_V1.xlsx` | 10 | 13 registry rows, rest empty |

### Reading the workbooks

Every sheet has a title banner in row 1 and a purpose note in row 2. **Real headers start
at row 3 or row 4** depending on the sheet. Never assume row 1. The main master sheets use
row 4; sub-sheets mostly use row 3.

Key columns for the query engine, all on `Recipe_Master`:
`Recipe_ID`, `Min_Age_Months`, `Max_Age_Months`, `Age_Group`, `Diet_Type`, `Meal_Type`,
`Texture`, `Allergen_Tags`, `Clinical_Tag`, `Growth_Target`, `Region_Culture`, `Country`,
`Season`, `Budget_Band`, `Cost_per_Serving_INR`, `Post_Vaccine_Context`,
`Preparation_Method_FULL`, plus per-serving nutrition.

ID formats: `MG-R-00001` (recipe), `ING0001` (ingredient), `MG-M-*` (mapping),
`AF00`-`AF09` (age stage), `CL-IN-WB-KOL` (culture).

## Verified clean

Referential integrity is genuinely solid. Do not re-litigate these:

- Recipe_ID and Ingredient_ID: no duplicates, no orphans. 3317 mapping rows, zero FK
  misses in either direction. Zero unmapped recipes.
- Inline `Ingredient_IDs` on Recipe_Master matches the mapping table exactly for all 1000.
  ID / Name / Quantity list counts align on all 1000.
- Allergen propagation: zero omissions, zero phantom declarations. Every allergen declared
  on a recipe traces to an ingredient, and vice versa.
- Age logic: zero min>max, zero rows where ingredient min-age exceeds recipe min-age,
  zero honey below 12 months.
- Nutrition: kcal within 25% of the 4/4/9 macro calculation on all 1000. No implausible
  kcal/100g. All macro fields populated.
- `Substitute_Ingredient_IDs`: zero bad FKs. Bengali and Hindi names 406/406.
- Page Registry and Eligibility Matrix: 124/124 exact module match. Template FK clean.
- `Age_Feeding_Stage.Recipe_Master_Age_Group` covers all 7 recipe age groups.

## Blockers

### 1. Filter collapse - the product does not work as shipped

Tag columns are single-valued. Zero of 1000 rows carry more than one value in
`Clinical_Tag`, `Growth_Target`, `Season`, `Meal_Type`, `Texture`, or
`Post_Vaccine_Context`. Stacking three filters empties the result set.

Measured persona queries against the raw data:

| Query | Results |
|-------|---------|
| 8mo, vegetarian, no milk | 141 |
| + iron-deficiency support | 0 |
| 3yr, veg, peanut+milk allergy, constipation, W. Bengal | 0 |
| 3yr, non-veg, Nepal, lunch | 2 |

22% of age x region x meal cells are already empty before any clinical filter applies.

### 2. Infant clinical coverage gap

Age group x Clinical_Tag counts:

```
                Constip  General  Healthy  Iron  Picky  Recovery  Underwt
6-8 months           0       76        0     0      0        65        0
9-11 months          0       87        0     0      0        62        0
12-23 months        23       26       17    29     19        18       26
2-5 years           30       20       20    19     18        21       25
6-9 years           20       23       20    17     16        20       12
10-12 years         15       20       11    23     22        16       19
13-18 years         31       21       21    21     23        11       17
```

6-11 months has zero iron-support recipes. That is the peak window for infant iron
deficiency in South Asia. Unresolved clinical question, not just a data gap.

### 3. Recipe content is boilerplate

`Preparation_Method_FULL` has **6 unique texts across 1000 recipes**, differing only in
liquid volume (100mL / 120mL / 50mL). `Safety_Rule`, `Storage_Rule` and
`AI_Adaptation_Rule` have **1 unique value each**. Recipe names are combinatorial:
`{Region} {Ingredient1} & {Ingredient2} {Format}`. Prep and cook times snap to 4 and 6
distinct values.

This is the text users actually read. Until it is real, there is no product.

### 4. Culture master is unlinked

Recipes carry free-text `Region_Culture` with 9 values ("West Bengal / East India",
"South India", ...). The Culture master keys on `Culture_Code` (`CL-IN-WB-KOL`, 37 rows,
54 localization columns). **Zero of 9 match any culture field.** Step 7 of the engine spec
cannot execute. Culture covers 9 countries; recipes cover only India, Bangladesh, Nepal.

### 5. Nothing is approved

All 1000 recipes are `Draft - Culinary/Nutrition/Clinical Review Required`. All 406
ingredients are `Needs Validation` with `Data_Quality = Provisional planning value`. All
3317 mappings are draft, 939 flagged `Allergen_Review_Check = REVIEW`. 317 of 406
ingredients carry the allergen tag `"None identified in starter tagging"` - an admission
that tagging is incomplete, not a result.

`MadamGY_Review_Version_Control_Master_V1.xlsx` is an empty scaffold: Release Gate has one
row with 16 of 26 columns blank, Incident Log 17 of 19 blank, Reviewer Directory lists
roles but no names.

Do not ship pediatric feeding guidance on provisional data.

### 6. Bulk book generation is blocked on one real Google Form export

**Waiting on: a single exported sheet from a real doctor-facing form.** Not a sample anyone
constructs here - the actual export, with whatever the questions are currently worded as.

The requirement: doctors enter children into a Google Form, the responses are exported, and
one upload generates a book set per child. The mechanism is straightforward. The mapping is
not, and it is the whole blocker.

Google Forms exports its column headers as the **question text**, not as field names - "What
is the child's date of birth?" rather than `date_of_birth` - and that text changes whenever
anyone edits the form. So the header row has to be mapped to profile fields, and the mapping
has to come from a real export rather than from a guess about how the questions are phrased.
Guessing is how a column silently lands in the wrong field, which in this dataset means a
book generated against the wrong age band.

Two options once the export exists, and the first needs the file either way:

1. **Hand-written mapping**, checked in like `culture_region_map` and
   `book1_block_source`. Auditable, and it breaks loudly when the form changes.
2. **Mapping UI**, where an operator pairs columns to fields once per form version and the
   pairing is saved. Survives form edits without a code change, at the cost of a screen and a
   table.

Three decisions already settled, so they do not need re-litigating when the file arrives:

- **No row is skipped silently.** Every row either produces books or appears in a rejection
  report naming the row number, the column and the reason. Good rows process; bad rows are
  reported. That is the hard rule applied to a batch: an unexplained absence is the failure
  mode, not a shorter output.
- ~~**A special-care stop is not an error.**~~ Settled before the 2026-09-05 amendment and
  no longer applicable: a STOP-REVIEW condition produces books like any other row. Nothing in
  a batch is withheld for a clinical reason, so the report has two outcomes rather than three.
- **Books come back as one archive** - `<child>-book1.pdf` and `<child>-book2.pdf` per child
  plus a `report.csv` covering both outcomes.

Two things to know before scoping it:

- **No cover photographs.** A spreadsheet cannot carry one. A column of image URLs would mean
  this service fetching arbitrary remote files, which is a different security question and
  needs its own decision.
- **It needs a job queue, not a request.** Each print is roughly 19 seconds on the current
  free instance, so 200 children is over an hour - far past any HTTP timeout. That is real
  work and the largest part of the estimate.

## Non-blocking issues

- 304 of 406 ingredients (75%) appear in zero recipes.
- Evidence IDs are fragmented across 5 registers with colliding names
  (`EV-WHO-IYCF` vs `EV-WHO-IYCF-2021`, `EV-WHO-GROWTH-0-5` vs `EV-WHO-GROWTH-2006`).
  Book 1 uses a separate `IAP-*` namespace. Only matters once citations are displayed.
- Page Registry module IDs (`B1-00`..`B1-58`, 124 modules) do not match Book Content
  Master block IDs (`B1-001`..`B1-032`, 64 blocks). Zero overlap, different section
  content. This is a PDF/book rendering problem. **The website does not hit it. Parked.**
- Ingredient sourcing: IFCT-2017 (320), USDA fallback (57), BD-FCT-2013 (29).

## How each blocker is handled in Phase 1

None of these need the provider, and none are fixed by inventing values.

| Blocker | Phase 1 handling |
|---------|------------------|
| 1. Filter collapse | Implement NT00-NT12 as a **ranker**. Rankers cannot return zero. No new tags invented. |
| 2. Infant clinical gap | **Do not fill it.** Log it in the gap register, show "limited clinical data for this age band" in the UI. |
| 3. Boilerplate prep text | Done, partially. Dish-format + ingredient join into `recipe_method_external` with source, row id, URL and confidence. Covers 166 of 940; the rest have no valid external analogue and get no suggestion. Provider column untouched. |
| 4. Culture unlinked | Done. The `culture_region_map` seed, 29 hand-written rows, migration `0002`. Both join directions asserted by the integrity suite. |
| 5. Nothing approved | Keep `Review_Status` verbatim, surface as a provisional-data banner. Never mark anything approved locally. |
| 6. Bulk input mapping | Not a Phase 1 item. Blocked on one real Google Form export; nothing to build until the header row is known. |

Blocker 2 is the one to resist. There is no verified source for a 6-11 month iron-support
recipe that the provider did not supply, so the honest output is the gap itself. Writing
infant feeding content to fill a hole in a pediatric dataset is exactly the failure the
hard rule exists to prevent.

### To send the provider

The first two are courtesy. The third is a finding and should go with the numbers.

- Are the preparation methods placeholders, and is a real version coming?
- Is the 6-11 month clinical gap deliberate or unfinished work?
- **The nutrition audit found 22 confirmed discrepancies against IFCT 2017**, the table
  the ingredient master itself names as its source. Brinjal is listed at 143 kcal/100g
  against IFCT's 27, in 89 recipes. Query `nutrition_discrepancy_report` for the list.

Both answers change what the tool can responsibly show, so chase them.

## External datasets

Every external source needs a use basis that survives operational use, and attribution in
the README regardless. See "Scope" above: the recipe corpus's upstream licence is unstated
and is an open question, not a settled one.

**Regional scope applies to external data too.** The corpus has to match the food the
recipes describe. A Western recipe set can supply the *word* "saute" but it cannot tell
you how a Bengali household cooks shukto or how a Dhaka kitchen handles hilsa, and a
plausible-looking method for a dish it has never seen is exactly the invented content the
hard rule forbids. So: **South Asian sources only, weighted toward Indian and Bengali
cuisine.** Bulk Western corpora are excluded, not deprioritised.

### Tier 1 - use these

| Dataset | Size | Region | License | Use for |
|---------|------|--------|---------|---------|
| [IFCT 2017](https://zenodo.org/records/7088653) | 528 foods, 151 nutrients | India | Other (Open), NIN Hyderabad | Audit the 320 IFCT-sourced ingredients. **Primary** nutrition reference - it is the source the provider already cites |
| [Anupam007/indian-recipe-dataset](https://huggingface.co/datasets/Anupam007/indian-recipe-dataset) | 5,940 recipes, 82 cuisines | India | **unstated upstream** - unresolved | **Real prep text** - fixes the boilerplate blocker. Filter to Bengali and East Indian cuisines first, then the rest of India |
| [Bangladesh FCT 2013](http://www.fao.org/infoods/infoods/tables-and-databases/faoinfoods-databases/en/) | ~380 foods | Bangladesh | FAO/INFOODS, open | Audit the 29 `BD-FCT-2013` ingredients against their own stated source |
| [Open Food Facts](https://world.openfoodfacts.org/data) | 3M+ products | global, filter to IN/BD | ODbL 1.0 | Allergen cross-check on the 317 untagged ingredients. Filter to India and Bangladesh country tags |
| [USDA FoodData Central](https://fdc.nal.usda.gov/api-guide) | 600k+ foods | US | CC0 public domain | **Fallback only**, for the 57 ingredients the provider itself sourced from USDA. Never used to override an IFCT value |

### Tier 2 - optional, if scope allows

| Dataset | Size | Region | Use for |
|---------|------|--------|---------|
| [Khana](https://arxiv.org/html/2509.06006v1) | 131k images, 80 labels | India | Recipe card imagery for Indian dishes |
| [FoodBD](https://www.ncbi.nlm.nih.gov/pmc/articles/PMC12801922/) | 3,523 meal images | Bangladesh | Imagery for the 100 Bangladeshi recipes |
| [IndianFoodNet / Food-101-Indian variants](https://huggingface.co/datasets?search=indian%20food) | varies | India | Additional Indian dish imagery if Khana coverage is thin |
| [WHO IYCF indicators 2021](https://www.who.int/publications/i/item/9789240018389) | PDF only | normative | Normative source behind the Age/Feeding Stage master |

### Excluded, and why

Not "lower priority" - these do not get used at all.

| Dataset | Why excluded |
|---------|--------------|
| RecipeNLG (2.2M) | Licensed for non-commercial research only, which no longer applies. Also overwhelmingly Western: a high-Jaccard match to a Western dish is a wrong match dressed as a confident one |
| Recipe1M+ | Same licence problem, same Western-dominant scraped corpus |
| datahiveai/recipes-with-nutrition | Nutrition attached to scraped recipes, which rule 4 below already forbids as a nutrition source, and its recipes are not South Asian |
| Culinary Recipes Dataset (Zenodo, 50k) | Clean and well-labelled, but not regionally relevant. Nothing it offers is not better served by the Indian set |

### Accuracy rules for external data

The point of external data here is verification and gap-filling, not bulk. A bigger
jumbled corpus is worse than a small correct one. Non-negotiables:

1. **Never overwrite a provider column.** External values go in new columns suffixed
   `_External`, alongside a `Source` and a `Match_Confidence`. The provider's data stays
   the reference; yours is the annotation.
2. **Threshold every fuzzy join and record the score.** Ingredient-overlap matching below
   ~0.6 Jaccard is noise. Reject rather than accept a weak match - an unmatched recipe is
   honest, a wrong match is not.
3. **Hand-check a sample before trusting a join.** Pull 20 random matched pairs and read
   them. If more than 2 are wrong, raise the threshold and rerun.
4. **Nutrition never comes from a recipe site.** Scraped recipe corpora carry unreliable
   nutrition. Nutrition comes from IFCT 2017 or USDA FDC only; recipe corpora supply
   method text and cuisine labels, nothing else.
5. **Every external row keeps its provenance** - dataset name, row id, URL. Needed for the
   report's attribution section, and it makes a wrong value traceable instead of mysterious.
6. **Match the region before matching the ingredients.** A join is only attempted between
   a recipe and an external row from the same country, and preferably the same cuisine
   cluster. A Punjabi method text on a Bengali recipe is a wrong match even when the
   ingredient overlap is high, because the two cuisines cook the same vegetables
   differently. Enforced by joining within `region_focus` scope; `enrichment_scope = false`
   regions (Nepal) get no join at all.

### How to use them

1. **Prep text (blocker 3).** The Indian recipe dataset is the right shape:
   `TranslatedRecipeName`, `TranslatedIngredients`, `TranslatedInstructions`,
   `Cleaned-Ingredients`, `TotalTimeInMins`, `Cuisine`. Work the regions in focus order -
   Bengali and East Indian cuisines first (295 recipes, the ones a West Bengal reader
   actually sees), then the rest of India, then Bangladesh. Join to `Recipe_Master` on
   ingredient overlap (Jaccard over `Cleaned-Ingredients` vs `Ingredient_Names`) **within
   the same region**, take the best match above the threshold, and use its instructions as
   a **suggested method** shown beside the provider's boilerplate. Do not overwrite the
   provider column - add `suggested_method_external` plus `source_dataset`, `source_row_id`,
   `source_url` and `match_confidence`, and label it in the UI.
2. **Nutrition audit.** Import IFCT 2017 and diff against `ingredient_master` on
   `energy_kcal_100g`, `protein_g_100g`, `iron_mg_100g`. Anything off by more than 20%
   is worth a look. This also tells you whether `Provisional planning value` means real
   uncertainty or just an unset field. Only 102 of the 406 ingredients are actually used
   by a recipe (`GAP-007`), so audit those 102 first: 79 IFCT, 12 USDA, 11 BD-FCT. That
   is an afternoon of work rather than a week, and it covers everything a user can see.
3. **Allergen gap.** 317 of 406 ingredients say `"None identified in starter tagging"`.
   Open Food Facts has allergen and trace-allergen fields, but it is branded packaged
   products - coverage of "pointed gourd" or "sattu" will be thin. Filter it to Indian and
   Bangladeshi country tags and use it to catch obvious misses (nuts, sesame, dairy, soy)
   rather than as a complete audit. An unscreened ingredient stays unscreened in the UI;
   it is never rendered as "no allergens".
4. **Culture linkage (blocker 4).** No dataset fixes this. Done: the 29-row hand-written
   `culture_region_map` seed in migration `0002`, asserted in both directions by the
   integrity suite.

## Stack

Backend Go, frontend Next.js, Postgres. Standard layout:

- `cmd/server/main.go` entry point. `internal/` for all app packages.
- `internal/api/` router and middleware, `internal/api/handlers/` one file per resource,
  `internal/db/` queries and migrations, `internal/models/` shared types,
  `internal/engine/` the recipe selection pipeline.
- Router: chi. Middleware order: recover, logger, CORS, auth.
- Postgres via sqlc. golang-migrate, run automatically on startup.
- Config from env vars via a single `config` package, fail fast on missing vars.
- Errors wrapped with `fmt.Errorf("...: %w", err)` at each boundary. Sentinel errors for
  conditions callers branch on.
- Table-driven tests, package-local (`foo_test.go`).
- Frontend: Next.js App Router, React, Tailwind. All API calls through one `src/lib/api.ts`
  client.

Local Postgres via a throwaway docker container (`scripts/dev_db.fish up`). Production is
the Render blueprint in `render.yaml` -- database, API and console deployed together as one
stack, not split across providers. See "The book renderer" section below for why (Chromium
+ Bengali fonts need a Docker image, not a native build).

### What exists now

```
cmd/import/                     xlsx -> Postgres, idempotent, scope-filtered
cmd/enrich/                     external datasets -> annotation tables, -sample to hand-check
internal/config/                env loading, fails fast
internal/xlsx/                  workbook reader, declared header rows
internal/importer/spec.go       30 sheet -> table bindings
internal/importer/importer.go   upsert + sweep, content hashing
internal/importer/gaps.go       gap register re-measurement
internal/db/db.go               pool + migrate on startup
internal/db/migrations/
  0001_provider_core            21 provider tables, columns verbatim
  0002_annotations_and_seeds    culture_region_map, region_focus, gap_register,
                                cuisine_option, normalisation views, import audit
  0003_nutrition_ranker         NT00-NT12 ranker, fruit/veg and diversity measures
  0004_scope_india_bangladesh   region scope, rows_skipped accounting
  0005_external_data            external_source, external_recipe, composition, audit
  0006_recipe_format_map        dish-format matching, deep-fry exclusions
  0007_nutrition_qualifiers     food-form guard (oil/leaf/flake are different foods)
  0008_match_certainty          exact vs probable name match, discrepancy report
  0009_ifct_alias               hand-written food aliases + corrected ingredient view
  0010_recipe_nutrition_recomputed  recipe nutrition rebuilt from corrected ingredients
  0011_allergen_tag_vocabulary  bridges allergen_mapping's label vocabulary to the corpus's
                                literal allergen tag strings, marking genuinely absent tags
  0012_gap_register_additions   GAP-017..GAP-020, register goes from 16 rows to 20
  0013_book1_content            9 Book 1 tables, ai_can_draft CHECK gate, book_order
  0014_child_profile            child_profile + 4 child tables, dated growth, three-state allergy
  0015_special_care             9 special-care tables, 6 STOP-REVIEW condition gates
  0016_meal_category_map        meal_category_target -> recipe_master.meal_type, GAP-023
                                (354 of 940 recipes reach no Book 2 chapter)
  0017_recipe_version_gap       GAP-024, the recipe_version the Book 2 card schema requires
                                and recipe_master does not carry
  0019_recipe_format_mark       28 dish formats -> 11 drawn marks, covering all 940 recipes
  0020_recipe_composition_share ingredient mass by food group. Computed, correct, and not
                                printed: see the migration's own note
  0021_recipe_photo             commissioned recipe photographs, empty by design. GAP-025 stops
                                being a seeded 940 and becomes a count against this table
  0018_book1_block_sources      book1_block_source: which provider rows fill each Book 1
                                block, 37 hand-written rows. GAP-025 (no recipe imagery),
                                GAP-026 (no red-flag/doctor-approach text on 27 blocks),
                                GAP-027 (feeding stages stop at 216mo, blocks declare 228)
  0022_food_safety_evidence_gap GAP-028: 7 of 8 food_safety_sop rows cite an evidence_id
                                (EV-CDC-FOODSAFETY, EV-WHO-FIVEKEYS) with no row in
                                evidence_reference_master. Rule text still prints; citation
                                line is blank until the provider adds those two rows.
  0023_blocker_to_warning       renamed gap_register severity 'blocker' -> 'warning' on the
                                nine rows that carried it (GAP-001..004, 017, 019..021, 023).
                                Nothing in this codebase enforces a gap_register severity as
                                an actual stop - only the special-care gate does that, in
                                code - so 'blocker' overstated what the label does.
```

**Migrations 0012 and 0013-0014 were authored on separate branches and merged after the
fact, so any database built before that merge is at the wrong version.** golang-migrate
tracks a single version integer: a database that applied 0013 and 0014 first sits at
version 14 with 0012 never having run, and it will not go back for it. There is no
migration-level fix, and the schema_migrations version is not evidence either way. Rebuild
any development database created before this merge:

```
scripts/dev_db.fish down && scripts/dev_db.fish up
go run ./cmd/import && go run ./cmd/enrich
```

The check that it worked is `SELECT count(*) FROM gap_register` returning 28, not 16, 20, 22, 24 or 27.

```
internal/db/integrity_test.go   22 invariants + row counts + idempotency
internal/db/persona_test.go     5 persona queries + allergy-filter guard
internal/db/external_test.go    provenance and no-overwrite invariants
internal/db/corrected_test.go   corrected layer + the brinjal-is-not-egg regression
internal/db/book1_test.go       Book 1 row counts, ai_can_draft gate, book_order, assembly-step gap
internal/enrich/                tokenising, matching, gap refresh
internal/enrich/tokens_test.go  tokeniser, jaccard, cover, qualifier and boundary guards
internal/profile/               stored profile -> engine input: dated growth, three-state
                                allergy, expiring acute conditions
internal/profile/profile_test.go  round-trip, age derivation, suspected-allergen and
                                acute-expiry conversion
internal/book/                  Book 1 and Book 2 assembly, html/template rendering, PDF print
internal/book/sources.go        the four Book 1 provider tables + age_feeding_stage_master
internal/book/tracker.go        declared columns -> blank forms, and the has-content guard
internal/book/set.go            one run -> both books, one asOf, omissions partitioned
internal/book/set_test.go       both books produced, one instant, blocked whole, omission split
internal/book/templates/        base + tokens.css, 14 Book 1 and 7 Book 2 block templates
internal/book/marks/            11 line-art dish-format marks, embedded, validated inert
internal/book/marks.go          mark lookup, and the refusal of external food photographs
internal/book/colwidth.go       table column widths computed from what the column holds
internal/book/pagepolicy.go     the four Book 1 blocks that take a sheet whatever part they are in
internal/book/pagefit_test.go   printed-page guards: fill, near-blank sheets, orphaned openers
internal/book/assemble_test.go  block and meal-category conservation, allergy status on paper
internal/book/render_test.go    template dispatch, writing lines, typography floors
internal/book/pdf_test.go       real print, skipped when no browser is installed
data/external/                  downloaded datasets + SHA256SUMS
scripts/dev_db.fish             throwaway Postgres
scripts/fetch_data.fish         download external datasets, verify checksums
```

### The book renderer

`internal/book/` assembles a child's Book 1 (daily-life guidance) and Book 2 (recipe book)
from the imported masters and the stored profile, renders them with Go `html/template`, and
prints them to PDF through headless Chromium (chromedp).

Chromium rather than a Go PDF library because all 406 ingredients carry Bengali names, and
Bengali needs conjunct formation and matra repositioning that no Go PDF library shapes. A
renderer that silently mis-shapes an ingredient name is worse than one that is absent, so a
missing browser is reported as `ErrChromiumUnavailable` (HTTP 503) rather than falling back.
A print that fails with a browser present is `ErrPrintFailed` (HTTP 500) - the two need
opposite operator responses, so they are never merged.

**Printing needs a Chromium on PATH** under any of `google-chrome-stable`, `google-chrome`,
`chromium`, `chromium-browser`, `chrome`, `headless-shell` or the other names chromedp
resolves - `browserNames` in `pdf.go` mirrors chromedp's own list and must be kept in sync
when that dependency is bumped. Without one, `/preview` still works (it returns HTML) and
`.pdf` and `books.zip` return 503; `pdf_test.go` skips.

**A run produces both books.** `AssembleSet` reads the stored profile once, captures one
`asOf`, and assembles Book 1 and Book 2 from it. Two separate requests can straddle a
birthday, a growth measurement or an allergy edit and hand a family a Book 1 and a Book 2
that state different ages for the same child; one run cannot. The set is what the console
calls, and the per-book routes remain for fetching one book directly.

| Surface | What it is |
|---|---|
| `POST /api/books/generate` | **the console's action** - a whole child inline, both books back, nothing stored |
| `POST /api/books/generate.zip` | the same run, both books printed, one archive |
| `POST /api/books/generate/{book1\|book2}.pdf` | the same run, one book printed |
| `GET /api/books/{childID}/preview` | one run from a **stored** profile, both books, omissions split three ways |
| `GET /api/books/{childID}/books.zip` | both printed PDFs, named `{childID}-book1.pdf` and `-book2.pdf` |
| `GET /api/books/{childID}/{book1\|book2}/preview` | one book as HTML, omissions in `X-Book-Omissions` |
| `GET /api/books/{childID}/{book1\|book2}.pdf` | one printed PDF, same header |
| `/books` in the console | one Generate action, tabs over the two generated books, both downloads |

A zip rather than one merged PDF: they are two books with their own covers and their own page
numbering, and merging would renumber Book 2's pages behind Book 1's so that a page reference
printed inside either book stops matching the page it is on.

**Generation does not need a stored child.** `POST /api/books/generate` takes the whole child
in the request - name, date of birth, sex, language, food practice, allergies, conditions,
growth measurements and an optional cover photograph - and returns both books. Nothing is
written to the database. That is one step instead of two for an operator, and it means a
consultation that produces a book does not also produce a stored record of a child; the
`{childID}` routes remain for a profile that genuinely is stored.

The same vocabulary and constraint checks run either way. A profile that would be rejected as
a saved row is rejected as a generated book too, because the failure being prevented - a
region the corpus does not carry, silently producing a book ranked against nothing - is about
the book rather than the row.

**The cover photograph** is uploaded with the form and embedded in Book 1 as a data URI. It is
never stored, never written to disk, and never appears in Book 2, which is a working recipe
document. `internal/book/photo.go` validates it: the media type must be `image/png`,
`image/jpeg` or `image/webp` from an allowlist, and the payload must be base64 that decodes.
SVG is refused deliberately - it is a document that can carry script, and it would be embedded
into a page this service renders in a real browser.

`ChildPhoto.DataURI` is `template.URL`, not `string`, and the type is load-bearing:
`html/template` refuses to emit a `data:` URI in a `src` attribute and silently rewrites it to
`#ZgotmplZ`, so a plain string produced a cover with a broken image and no error anywhere.
That escape hatch is only sound because `ParsePhoto` is the only way to build one.

Set omissions are split into `profile_omissions`, `book1_omissions` and `book2_omissions`. An
omission both assemblers reported is a fact about the child's stored profile rather than about
either book - a suspected allergen, an expired acute condition - and is listed once, so an
operator is never left deciding whether a repeated line is one finding or two.

### Book 1's content was already in the database

Until 20 August 2026 a Book 1 for a four-year-old was eleven pages. Twenty-five of the
thirty-two content blocks reported `has no template mapping and was not rendered` - accurate
about the code and wrong about the data. The provider had shipped the content in four tables
that migration `0013` imported and nothing queried:

| Table | Rows | Fills |
|---|---|---|
| `book1_daily_life_module` | 13 | sleep, screens, teeth, toilet training, activity, school, behaviour, self-care, adolescent - each with a reference standard, a progress goal, red flags and a referral |
| `book1_monitoring_template` | 18 | the column specification and frequency for every tracker |
| `book1_illness_feeding_block` | 5 | fever, diarrhoea, vomiting, constipation, recovery |
| `book1_evidence_source` | 13 | WHO and IAP citations, each with its stated limitation |

`age_feeding_stage_master` (10 stages x 43 columns) was a fifth: the engine had read it since
Phase 2 and the book never had. It is the provider's answer to "what should a parent know
about feeding a child this age", written out in full sentences.

**Reading `writable_fields` as a tracker's column headings is following the provider's layout
declaration, not inventing a layout.** Every block row carries `table_or_format` ("Sleep diary
+ comparison table"), `writable_fields` ("Bedtime; sleep onset; waking; naps; night waking;
snoring; parent note") and `monitoring_fields` ("Age/routine target vs actual"). That is a
form specification. A blank form drawn from it invents nothing. Drafting the guidance prose
those pages carry no text for still would, and is still forbidden.

Three daily-life columns - `parent_actual_status`, `date_or_frequency`,
`parent_example_or_note` - are empty on all thirteen rows, and empty by design: they are the
parent's side of an ideal-versus-actual table. They render as writing lines, never as empty
cells, because an empty cell reads as data nobody had.

The map from block to source rows is hand-written in `book1_block_source` (migration `0018`,
37 rows) because the workbook carries no foreign key between the tables - the join is by
meaning, and a fuzzy name match would put a toilet-training red flag on a dental page. The
reading is recorded in `docs/book1-block-sources.md` and asserted in both directions by
`TestBlockSourceSeedResolvesBothWays`.

Result: 31 of 32 blocks render, and a four-year-old's book is 42 pages.

**B1-004 is the one block that stays unmapped, permanently.** Growth trend interpretation
declares a z-score/percentile engine as its input. Interpreting a trend means computing
against the WHO reference tables this project does not carry, and a trend stated without them
is a clinical finding with no source. `TestOnlyTheZScoreBlockIsUnmapped` holds it there and
names it, rather than counting omissions.

**What conservation accounting could not see.** `rendered + reported == total` held at
7-plus-25 exactly as well as it holds at 31-plus-1, which is how the book shipped nearly empty
with a green suite. Four defects on this change were invisible to every count and were found
only by printing a book and reading the pages:

- Four feeding blocks shared one template and printed the identical twenty-row table four
  times consecutively. Fixed by `stageFacet`, which gives each the slice its own
  `table_or_format` declares; pinned by `TestTheFourFeedingBlocksDoNotPrintTheSamePage`.
  B1-011 and B1-014 had the same defect on the milestone table.
- B1-016 populated a tracker that `B1-ILLNESS-01` never rendered - content present in the
  model, absent from the page, with both halves passing their own check. Fixed by extracting
  a single `B1-GRID`; pinned by `TestEveryContentKindReachesThePage`, which renders every
  content kind through the real templates and requires each to appear.
- `break-inside: avoid` on a whole daily-life domain made it unsplittable, so it jumped the
  page and left a section band alone on a sheet. A domain runs taller than a page, so "keep
  together" is a promise the fragmenter cannot keep. Only the small units stay whole now.
- An empty `<div class="page-break">` after the cover was harmless while `.page-break` meant
  `break-after` and became a blank page 2 the moment it meant `break-before`.

Page fitting is deliberate and coupled: `trackerRowsByFrequency` in `tracker.go` and the row
height on `.tracker td` in `tokens.css` are set against each other so a domain and its grid
share one page. Changing either without re-printing a book and looking at it will silently
reintroduce two half-empty pages per domain.

Where the two masters say the same thing, it prints once. A daily-life domain's
`concern_or_red_flag` and its monitoring template's `alarm_column` are the same warning in
different words ("Dental pain, swelling, trauma, visible caries concern" against
"Pain/swelling/trauma/caries concern"); the fuller sentence prints and the shorter copy is
suppressed. That is declining to print the same content twice, not dropping provider content.

**Recipe photographs do not exist and are not coming from a dataset** (`GAP-025`). No workbook
carries an image column and neither loaded external dataset has one. The Tier 2 image sets
label dish types, not the 940 combinatorially-named provider recipes, so a join would
reproduce the wrong-match failure already measured on method text - and neither has a use
basis for operational output. Filling this needs photographs commissioned against the recipe
list, not another join.

**Twenty-seven blocks declare a red-flag or doctor-approach box the workbook ships no text
for** (`GAP-026`). Where a mapped source row supplies `concern_or_red_flag` or
`approach_doctor_or_specialist`, it prints verbatim. Where none does, the page prints the
heading and a writing line. This is the item to chase the provider on.

### Page fitting is measured, not argued about

`rendered + reported == total` held perfectly while Book 1 printed nearly empty, which is how the
book shipped at seven-plus-twenty-five with a green suite. Conservation accounting cannot see a
sheet with four lines on it: the four lines are rendered, nothing is missing, every count agrees.

`internal/book/pagefit_test.go` reads the printed PDF through `pdftotext -bbox` and holds both
books to three things:

| Guard | State |
|---|---|
| Pages ending above 62% of the text block | budget, **8** of 60, lowered by every change that improves it |
| Pages holding almost nothing (under 15%) | **none**, and there is no budget for this |
| Pages opening on an orphaned warning or a bare column header | **none** |

**It measures ink, not text, and that correction changed the answer.** These books are largely
blank forms, and a writing line is a ruled stroke carrying no characters - so `pdftotext` reported
a sheet holding a six-row grid as ending at the grid's column header, the last thing on it that
happened to be words. Measured that way a page three-quarters full of ruled lines looked like a
page ending at 35%, and the pages the guard named as its worst offenders turned out on inspection
to be full. The page is now rasterised and scanned for its lowest non-white pixel, which sees
rules, borders, bands and writing lines the way a reader does. The budget went from a reported 21
to a real 8 on the same document.

It needs poppler and a Chromium and skips without either. A skipped guard is not a passing guard.
Set `BOOK_PAGE_DUMP=<dir>` to get both printed PDFs written out, because looking at the sheets is
not optional for layout work: every defect these guards exist for was found by printing a book
and reading it, never by a count.

**Book 1's sections flow.** A break is emitted before the first section and before the four
full-page forms `internal/book/pagepolicy.go` names, and nowhere else. Three policies were printed
and measured against the same child:

| Break policy | Pages ending above 62% |
|---|---|
| before every block | 18 of 47 - a three-line block took a whole sheet |
| once per provider part | 10 of 61 |
| flow, breaking only for full-page forms | **8 of 60** |

So `book1_content_block.part` went the same way the per-block break did. The parts are a real
grouping - profile with consultation summary, growth with its trend page - and reading the printed
book showed the grouping survives without a page break enforcing it, because the parts are already
adjacent in `book_order` and every section carries its own heading and rule. What the break added
was white paper. The four full-page forms stay in code rather than in a table: putting this
project's printing decision in the database would dress it as the provider's.

**Table columns are sized from what they hold** (`colwidth.go`). `table-layout: fixed` is not
negotiable - without it one over-wide table silently scales the whole document, which is how a
book printed at 79% with 10.5pt body text landing at 8.3pt - and what it costs is that every
column is equal unless something says otherwise. An equal column narrower than its longest word
breaks that word: `HEAD CIRCUMFER/ENCE`, `Language/cognitiv/e`, `IAP-STG-CONSTIPATIO/N` were all
read off printed sheets, and a broken identifier is a wrong identifier. Slashes and hyphens are
not break opportunities here for exactly that reason. It also bought four sheets, because a
column wide enough for its longest word is a column whose rows are two lines rather than four,
and a row is unbreakable.

**A blank form protects only its last four rows.** Grouping every row into fours was tried first
and measured worse - a group that will not fit moves whole, so every grid gained up to 26mm of
waste. Only the tail was ever the problem: a break inside the body of a form leaves a usable
continuation with its header repeated, while a break four rows from the end leaves a stub on a
sheet nobody wanted to print.

### Book 2 has no pictures on a recipe page

**A recipe page prints no image of any kind.** Not a photograph, and not the drawn dish-format
mark. The mark printed originally, was removed, printed again briefly on 2026-09-04, and was
removed the same day: a per-card icon read as a repeated template tell rather than a useful
picture, on a book that carries scattered decorative watermark art on every page instead. The
artwork itself is unchanged and still used - eleven embedded SVGs in `internal/book/marks/`,
covering all 940 in-scope recipes through twenty-eight provider formats mapped to eleven
archetypes (`recipe_format_mark`, migration `0019`). `RecipeCard.Mark` still resolves for the
JSON API. Only the recipe template stopped printing it.

**The dish-format photography pipeline is deleted** (migration `0031`, 2026-09-06). Migration
`0026` had built one: two cleanly-licensed image datasets (CC0 and CC BY 4.0), a hand-written
41-row label-to-archetype map, `dish_format_photo` holding matched bytes, and `cmd/photomatch`
to fetch and match - the point being a photograph of the dish **format**, never of the specific
recipe, exactly the order of claim the drawn marks already made. Nothing ever printed it. Both
mark removals above left `RepresentativePhoto` resolving on every card anyway: a query and a
base64 encode per recipe, into `RecipeCard.Photo` (`json:"photo"`) that the console never read
and the template never rendered.

So this is not a reversal of the photography policy - it is deleting machinery for a picture the
book had twice decided not to show. `GAP-029`, which measured that pipeline's coverage, is
deleted with it; its `ui_behaviour` had already gone false ("then prints the photo instead"),
which is its own evidence that the gap outlived the feature. The gap register returns to 28.
`GAP-025` and `recipe_photo` are untouched and still open - they were always the separate,
per-recipe commissioned-photograph question. If a recipe page ever wants a picture again, `0026`
is in git history with its schema and every seed row, and `0031`'s own down restores them.

**Photographs are still refused, and the refusal is now on the record rather than an omission.**
`data/external/indian_food_dataset.csv` does carry an `image-url` column across the 3,970 rows
loaded here. It is unusable four ways, any one of which is enough:

1. The image is of a **different dish**. The format map licenses an external row to supply
   *method text for the same format* - a khichdi method for a khichdi. A photograph is the
   stronger claim that this is what your dish looks like, in the one medium a reader cannot
   check. It is the wrong-match failure already measured at four calibration thresholds.
2. The corpus's upstream licence is **unstated**, already an open blocker, and its images are
   third-party photographs from recipe sites.
3. Printing would mean this service **fetching arbitrary remote files** into a document handed to
   a family - the question `CLAUDE.md` already declines for bulk cover photographs.
4. The print browser **blocks all network by design** (`--host-resolver-rules=MAP * ~NOTFOUND`).
   Unblocking it for pictures would undo a security fix.

`GAP-025` is unchanged in substance and changed in kind: `recipe_photo` (migration `0021`) is the
empty table a commissioned photograph lands in, and the gap is now counted against it by the
importer rather than restated as a seeded 940. A gap that cannot notice being filled stays open
on paper after it has closed in fact.

The marks are validated as inert markup rather than trusted: no script, no external reference, no
raster payload, `currentColor` only, `<title>` but no `<text>`. The print tab already disables
script and blocks network, so that is defence in depth - but these are the first assets here
authored as markup, and one that would be dangerous if either control were relaxed should not be
checked in.

**The composition band is computed and not printed.** `recipe_composition_share` (migration
`0020`) is what a dish is made of by ingredient mass. The band was drawn, measured and removed: a
recipe page already ends at about 86% of the text block, and a bar plus a seven-group key added
roughly 20mm however it was placed, pushing eleven of twelve trackers onto sheets carrying nothing
else. One recipe on one page is the oldest rule in cookbook layout. The view stays, because the
place for a derived value with its formula and its basis is the operator console, which is a
screen and has room.

### The console shows the printed PDF

The console embeds the real printed PDF, not the HTML. Printing costs one warm-browser render and
it is the only way what an operator approves is what a family receives; it also means "Open in a
new tab" reuses the blob rather than printing again. When Chromium is unavailable the HTML preview
is shown instead, with a line saying it is an approximation - a 503 is a fallback, not an error,
because the preview genuinely works.

**The HTML preview finally has screen styling.** `tokens.css` carried exactly one screen rule, so
the preview laid a 170mm design out at the iframe's own width - about 1700 CSS pixels. Every grid
spread, every table stretched, prose capped at the measure sat in a column four times too wide,
and no page boundary was visible. Most of what gets reported as misalignment was this rather than
the printed sheet. It is still an approximation and says so: without JavaScript a browser cannot
paginate, so the boundaries drawn are the breaks the document declares, not the breaks Chromium
resolves at print time.

**The cover is one sheet on both books.** Its foot block is absolutely positioned at the bottom of
a 248mm box rather than pushed there by a margin, so there is no distribution for the fragmenter
to resolve differently between the two books - the failure mode of both earlier flex attempts, and
of the block-flow version, whose single 105mm drop fitted the cover without a portrait and
overflowed the one with it by 7mm. The auto side margins now live in the same rule as the vertical
ones: they were set separately and a `margin` shorthand two rules later silently reset them, which
printed every cover title about 15mm left of centre.

**Both books carry a contents page**, built from the sections that actually rendered and never
from the block or meal-category master - both books omit units routinely, and a contents entry
for a page the book does not contain sends a reader hunting for nothing. Neither carries page
numbers: Chromium assigns those at print time and the template cannot know them.

### What the books know about a child, and what they do not

The child's own inputs live in `child_profile` and its four child tables. This is the whole
list, because "do we collect X?" is the question that decides whether a page can print X or
must leave a writing line for it.

| Input | Collected? | On the page |
|---|---|---|
| Name, date of birth, sex, language | yes, `child_profile` | Child Profile (B1-001), printed as stored |
| Diet, region, cuisine, budget, prep/cook time | yes, `child_profile` | drives Book 2 selection |
| Allergies, three-state | yes, `child_allergen` | Child Profile, confirmed and suspected both named |
| Dated growth measurements | yes, `child_growth_measurement` - date, weight, height, head circumference, three z-scores, interpretation, measured-by | Growth Monitoring (B1-003), one row per visit, oldest first |
| Clinical conditions | yes, `child_clinical_condition` | recorded in the engine's step list, and drives nutrition-target selection and the drafted modification notes |
| Food likes/dislikes | yes, `child_preference` | ranker only |
| **Vaccine history** | **no** - `book1_vaccine_schedule` is the IAP reference schedule, not this child's record | the tracker prints the schedule with blank columns to write in |
| **Development observations** | **no** - `book1_development_milestone` is the reference, not this child's record | the same: reference skill, blank observation columns |
| **Priority goals** | **no** - B1-002 (Consultation Summary, "Goals agreed with family") has no input behind it | unmapped, reported as an omission |
| **Clinician approval ID** | **no** - and see below | nothing prints one |

The four marked no are absent inputs, not rendering gaps. Printing any of them today would
mean inventing a vaccination the child may not have had, a milestone nobody observed, a goal
nobody agreed or an approval nobody gave. Each needs a table, a write path and an operator
surface before it can appear.

**The approval id is the one to be careful with.** `human_approval` on a block names a *role*
("Clinical editor", "Consultant + clinical editor"), not a person and not an id. If an
approval field is ever added it records a human's own sign-off and is written by that human;
nothing in this system may populate it, which is the same rule as "never mark anything
approved locally" applied to a new column.

`B1-004` (growth trend interpretation) is deliberately left unmapped next to `B1-003`. Its
declared input is a "z-score/percentile engine": interpreting a trend means computing against
the WHO reference tables, which this project does not carry, and a trend stated without them
is a clinical finding with no source. Recorded z-scores print because a clinician entered
them; none is ever computed.

Two rules the package enforces and that must not be relaxed:

- **A set is all-or-nothing: both books or an error.** There is no partial run handing over
  the daily-life book while the recipe book is withheld. Nothing withholds a book for a
  clinical reason any more (see the 2026-09-05 amendment above), so the only way a set
  returns nothing is a genuine failure; the all-or-nothing property survives with its other
  half removed.
- **Every unit of a book is either rendered or reported.** Block-level and category-level
  omissions carry the `[block] ` and `[meal category] ` markers and are counted against the
  corpus total by the conservation tests. A row left out of a block that did render is
  reported unmarked, because it is not an absent block.

The importer binds sheets to tables by snake-casing the workbook header and matching it
against `information_schema`, so **the migration DDL is the single source of truth** for
column names and types. A header with no column, or a `NOT NULL` column with no header,
is an error - never a silent drop.

### Verify before calling backend work done

```
go build ./...
go vet ./...
scripts/dev_db.fish up
TEST_DATABASE_URL=(scripts/dev_db.fish url) go test ./...
cd web && npm test        # vitest, jsdom; needs no database and no API server
```

The integrity suite needs a real database because it asserts constraints on imported
data, not on Go code. Without `TEST_DATABASE_URL` it skips, so `go test ./...` stays
green on a machine with no docker - but a skipped suite is not a passing suite. Run it
with the database before calling anything done.

The frontend suite is separate and needs neither a database nor a running API: it renders
components against jsdom. It is small on purpose - it pins the rendering decisions that
carry meaning, such as a confidence never rounding up to 100%, and does not attempt to
cover every component. `npm test` is `vitest run` rather than bare `vitest`, which would
enter watch mode and never exit.

### Data ingestion

The xlsx files are the source of truth until the provider moves to a real database. Import
them into Postgres rather than reading Excel at request time. Re-import must be idempotent
and must preserve the provider's own `Review_Status` values - never mark data approved on
our side.

Idempotency is implemented as upsert-on-primary-key plus a sweep that deletes rows no
longer present in the workbook - not truncate-and-reload, which would break the foreign
keys and destroy the hand-written seeds. Every table's written rows are SHA-256 hashed
into `import_table_stat`, so "did the re-import change anything?" is a query:

```sql
SELECT table_name FROM import_table_stat a
JOIN import_table_stat b USING (table_name)
WHERE a.run_id = 1 AND b.run_id = 2 AND a.content_hash <> b.content_hash;
```

## Repository

Private repo on GitHub. Standard flow:

- Never commit `.env` or `.env.local`. `.env.example` documents every variable.
- The 14 provider workbooks ARE committed, in `data/provider/` - they are the source of
  truth and the importer reads them directly. The Book Engine spec deliverables
  (docx/json/pdf) live alongside in `data/book-engine-spec/`.
- The external datasets are NOT committed. `data/external/*.csv` is gitignored;
  `SHA256SUMS` is tracked, and `scripts/fetch_data.fish` re-downloads and verifies them.
- Commit messages describe what changed and why. No attribution trailers of any kind.

## Environment variables

Document every required var here as it is added. Nothing is committed to `.env`.

Copy `.env.example` to `.env` to start.

| Var | Required | Purpose |
|-----|----------|---------|
| `DATABASE_URL` | yes | Postgres connection string |
| `XLSX_DIR` | no, defaults to `data/provider` | Directory holding the 14 provider workbooks |
| `PORT` | no, defaults to 8080 | HTTP listen port. Unused until Phase 2 |
| `SHUTDOWN_TIMEOUT` | no, defaults to `5s` | Positive Go duration for HTTP draining on SIGTERM/SIGINT; requests still active at the deadline are cancelled |
| `SHUTDOWN_CLEANUP_TIMEOUT` | no, defaults to `3s` | Positive Go duration limiting browser and database cleanup after draining or cancellation |
| `TEST_DATABASE_URL` | no | Throwaway database for the integrity suite. Unset, the suite skips |

| `PORTAL_LEGACY_GUARDIAN_UNTIL` | no, strict by default | Temporary API-first rollout deadline in RFC3339, at most 24 hours ahead at startup. Only omitted guardian fields bypass name matching until expiry; private credentials/grants remain mandatory. Unset after frontend verification. See docs/consultation-wallet.md. |
| `WALLET_ENCRYPTION_KEY` | no | Server-only payout encryption key: exactly 64 hexadecimal characters. Missing key disables destination saving and withdrawal requests, not captured earnings. Retain securely; do not replace without migrating encrypted history. |
| `PORTAL_PATIENT_TAX_POLICY` | no, owner-selected 18% by default | `owner-18-v1` or empty adds 18% to new orders. Explicit `inactive` preserves base-only pricing during API-first rollout. Existing orders retain their snapshots. Legal tax treatment remains separately unverified. |
| `PORTAL_WITHDRAWAL_DEDUCTION_POLICY` | no, owner-selected 18% by default | `owner-18-v1` or empty applies 18% to new withdrawals. Explicit `inactive` keeps requests provisional and blocks paid marks. Old provisional requests require cancellation/rejection and recreation. |

Wallet setup, financial invariants and deployment compatibility: [consultation wallet](docs/consultation-wallet.md).
