# Growth calculation contract

This implementation derives WHO scores from a single dated measurement. Historical entered scores, notes, source flags and exact decimal strings remain unchanged. Derived results do not select a nutrition target, diagnose a condition or create a growth plan.

## Supported inputs and ranges

Dates are exact YYYY-MM-DD dates. Age is measurement date minus birth date in whole days, not age at book generation. No prematurity or corrected-age assumption is made. The reference sex must be explicitly male or female; other or missing values have no selected reference. Numeric inputs must be positive and finite.

| Reference | Eligibility | Indicators |
| --- | --- | --- |
| WHO Child Growth Standards, pinned anthro | Days 0 through 1826, equivalent to age/30.4375 below 60 months | Weight-for-age, length/height-for-age, BMI-for-age, head-circumference-for-age, weight-for-length/height |
| WHO 2007, pinned anthroplus | Months [60,229), date inputs days 1827 through 6970 | Height-for-age and BMI-for-age |
| WHO 2007 weight-for-age | Months [60,121), date inputs days 1827 through 3682 | Weight-for-age only |

Weight-for-age at 121 months and above is unavailable. The endpoint follows the pinned official algorithm; “to 10 years” is not implemented as a birthday comparison. Head circumference and weight-for-length/height have no supported older reference. Unsupported indicators return explicit reasons, never extrapolated values.

Under five, recorded standing height before day 731 receives +0.7 cm to obtain length; recorded recumbent length from day 731 receives -0.7 cm to obtain height. Standing measurements below 9 standardized months (days 0 through 273) are withheld: upstream marks this measurement practice with c9mo_flag. Unknown position remains unknown. For the older reference, standing height must be explicit; the under-five correction is not extended to older recumbent measurements.

Weight-dependent indicators require edema explicitly absent. Unknown or present edema withholds them; no missing observation is converted to absence. Head circumference does not depend on position or edema. Height-for-age does not depend on edema. Weight-for-length requires adjusted length 45 through 110 cm; weight-for-height requires adjusted height 65 through 120 cm. No extrapolation occurs outside these inclusive measurement ranges.

## Method and provenance

For measurement y and source row parameters L, M, S:

`z = ((y/M)^L - 1)/(L*S)`; when L is zero, `z = log(y/M)/S`.

Define `C(z) = M*(1+L*S*z)^(1/L)`, or `M*exp(S*z)` for L zero. Weight-based results above +3 use `3 + (y-C(3))/(C(3)-C(2))`; below -3 use `-3 + (y-C(-3))/(C(-2)-C(-3))`. Height and head circumference use their LMS score directly. BMI is recorded weight divided by squared adjusted height in metres.

Daily age parameters use exact day rows. Length/height parameters interpolate L, M and S between adjacent 0.1 cm rows. Older ages use days/30.4375 and interpolate parameters between adjacent monthly rows. Supporting month 60 and terminal month 121/229 rows are retained, although the upper terminal row is not an eligible input itself. Selection is deterministic by sex and axis, without a fuzzy join; interpolation fraction is recorded explicitly.

Percentile is `50*erfc(-z/sqrt(2))` only for the unrounded score within [-3,+3]. No percentile is given outside that interval. Stored API results retain numeric calculation precision; books display z and percentile to two decimals. WHO plausibility flags follow upstream comparison of z rounded to two decimals: WFA outside [-6,+5], length/height outside [-6,+6], other supported indicators outside [-5,+5]. A flagged value is retained as a derived score with its quality flag. It is not a diagnosis or a reference-curve marker.

Each result includes a cloned raw input, input SHA-256, formula version, adjusted measurement and units, source URL/revision/SHA-256, actual reference rows and row IDs, and interpolation fraction. Profile calculations additionally retain the original six-key exact decimal map and a snapshot hash binding it to the input and visit date. Fresh calculation occurs for each read/generation; no derived score is persisted over an entered score. A private assembly snapshot binds calculations to the child identity, exact visit inputs and recorded measurement rows. Native preparation and both renderers reject changed, transplanted or deserialized calculation models, and altered native score tables. Regeneration from the canonical profile is required after JSON round trips. These hashes detect inconsistency; they are not signatures against an attacker who can rewrite trusted source snapshots.

## Operator and integration paths

The growth visit form collects nullable position and edema. Blank means unknown. Inline generation consumes both fields and includes the derived section in Book 1. Existing saved visits have an explicit “Save position and edema” action, protected by a growth revision check. It updates only those columns. If measurements, notes or dates are edited, that action is disabled; those edits remain generation-only under the existing workflow. New visits can be retained through the existing profile PUT API; this change does not add a general profile-creation UI.

Migration 0057 adds two nullable columns without defaults or a backfill. Historical rows remain unknown. The existing full profile write preserves metadata omitted by old clients; explicit null clears it. Six-key decimal preservation and source fields remain intact. The metadata-only endpoint requires both nullable keys and refuses stale or nonexistent visits atomically.

- `POST /api/growth/calculate`: stateless calculation, strict input DTO.
- `GET /api/growth/reference`: embedded source notices and full licence texts.
- `PUT /api/profiles/{childID}/growth-metadata`: explicit metadata updates with growth_revision.
- Profile GET adds growth_calculations; book assembly uses the same profile adapter for saved and inline data.

All endpoints use existing staff/write/profile access controls. Native Book 1 B1-09 and the legacy calculated-growth section show derived scores separately from the recorded table. B1-11 retains entered observations; no automatic trend interpretation is produced. Chart sources, rendering and eligibility are maintained separately by the chart implementation.

## Verification and rights

See [the exact source inventory](../internal/growth/data/README.md) for all nine datasets and retained licences. This records the package declarations and unresolved whole-product distribution obligations, not a blanket permission claim. User clinical authorization does not change licensing.

The numerical suite compares 316 synthetic input cases against unmodified official R implementations, including both sexes, tails, measurement endpoints, day 730/731, 1826/1827, 3682/3683, 6970/6971, fractional monthly ages, edema and position cases. Expected scores are upstream two-decimal outputs, compared within 0.005000001. Withheld cases are counted separately with explicit reasons. These are freshly generated upstream-oracle vectors, not pre-existing published survey data.

Three independent numeric worked examples from [WHO's 2007 computation guide, pages 4-5](https://cdn.who.int/media/docs/default-source/child-growth/growth-reference-5-19-years/computation.pdf) exercise central, upper-tail and lower-tail scores (1.47, 3.35, -3.80). Tests verify the printed LMS cutoffs within 0.005, the guide’s rounded intermediate arithmetic, and the unrounded tail result within the interval implied by those cutoff precisions. The lower-tail worked answer is -3.80 after rounded intermediate cutoffs; using the printed LMS coefficients without intermediate rounding gives approximately -3.79479. The central example uses a 0.005 tolerance. No figures or explanatory text are copied. The legacy SAS/STATA survey archives were investigated but are not included: their exact sample-output reuse basis remains unresolved.

Regenerate the oracle only in a coordinated runtime window:

`python3 internal/growth/testdata/generate_oracle.py /path/to/clean/anthro /path/to/clean/anthroplus`

The wrapper requires pinned clean Git trees, compares executed R/metadata bytes to their Git objects before and after the run, and writes oracle-receipt.json with input hashes, tree IDs, R version, container image, generator hash and CSV hash. It runs with one CPU, 768 MiB, no network, read-only sources and no automatic container removal. The Go tests also cover missing facts, date order/leap days, exact +/-3 percentile limits, immutable snapshots and source-row copies. Profile/API/book tests cover nullable persistence, stale writes, rollback, entered-score preservation and output tampering.

Official method sources: [WHO standards software](https://www.who.int/tools/child-growth-standards/software), [pinned anthro](https://github.com/WorldHealthOrganization/anthro/tree/b776d8a12b1c97369c748b561159fd2ec4f4db58), [pinned anthroplus](https://github.com/WorldHealthOrganization/anthroplus/tree/7cfcdb39026e9a55de55732bc3cf14c82261bcf7), and [WHO Anthro manual](https://cdn.who.int/media/docs/default-source/child-growth/child-growth-standards/software/anthro-pc-manual-v322.pdf).
