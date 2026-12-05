# WHO chart sources and scope

Checked 5 December 2026. `internal/whochart/data/sources.json` identifies each
official download URL, source page, worksheet, SHA-256, sex, indicator, axis,
row count and access date. The 18 original XLSX files are retained unchanged.
The chart code imports no WHO artwork, emblem, desktop executable or R code.

## Terms by material

- Numeric XLSX data: [WHO dataset terms](https://www.who.int/about/policies/publishing/data-policy/terms-and-conditions).
  Sections 1 and 3 support attributed inclusion in products for public-health
  purposes. Section 4 limits alterations; section 5 restricts promotion and
  transfers outside that grant. Sections 6 to 9 address endorsement, name/emblem,
  warranty and third-party material. This is a conditional public-health-use
  basis, not an unrestricted commercial licence. No separate permission or
  approval record is asserted.
- Construction: [WHO expanded-table instructions](https://cdn.who.int/media/docs/default-source/child-growth/child-growth-standards/indicators/instructions-en.pdf)
  describe local chart reproduction for national health cards and require
  checking plotted curves. They do not grant unconditional rights for every
  commercial product or overlay. This implementation treats an original,
  attributed numeric-data chart in the internal clinical-book workflow as
  within the dataset grant. Marketing, standalone data sales, broader changes,
  or a different product context require their own terms assessment.
- Artwork/publications: [WHO copyright policy](https://www.who.int/about/policies/publishing/copyright)
  and [permissions process](https://www.who.int/about/policies/publishing/permissions)
  apply separately. No published chart artwork or logo is copied.
- Software: the [Anthro desktop agreement](https://cdn.who.int/media/docs/default-source/child-growth/child-growth-standards/software/license2.pdf)
  and [AnthroPlus desktop agreement](https://cdn.who.int/media/docs/default-source/child-growth/growth-reference-5-19-years/user-license-agreement.pdf)
  restrict commercial use and modification, and do not permit incorporating
  their contents into fee-based products. The official
  [R package licence](https://github.com/WorldHealthOrganization/anthro/blob/master/LICENSE.md)
  is GPL-3; [AnthroPlus R metadata](https://github.com/WorldHealthOrganization/anthroplus/blob/main/DESCRIPTION)
  specifies GPL version 3 or later. These separate software terms do not license
  the XLSX assets. The original renderer imports neither desktop nor R code.
  Calculation-package provenance and applicable distribution obligations remain
  separate and must accompany integration of that dependency.
- [data.who.int terms](https://data.who.int/about/data/terms-and-conditions)
  do not establish a CC BY licence for these `cdn.who.int` downloads.

## Exact transformation

The renderer reads `SD3neg`, `SD2neg`, `SD1neg`, `SD0`, `SD1`, `SD2`, `SD3`
directly. It preserves every source vertex and joins adjacent rows with straight
segments. There is no curve fitting, decimation, LMS recomputation or percentile
calculation. The source files retain all other columns. The day 730/731 segment
is omitted for length/height, preserving the measurement-method discontinuity.
Older curves use the published month axis without inventing endpoint rows.

The plot mapping is derived geometry, not a clinical value:

```
pad = (maximum published SD value - minimum published SD value) * 0.05
ymin = floor(minimum - pad); ymax = ceil(maximum + pad)
x = 80 + (index - first source index) / (last source index - first source index) * 820
y = 565 - (measurement - ymin) / (ymax - ymin) * 500
```

Age in days and the effective measurement come from the validated calculation
adapter for that visit. For monthly axes, age is `age_days / 30.4375`, per WHO's
construction notes. Pixel positions use nearest-integer rounding. No child point
is clamped, extrapolated or joined to a future point. Black dots are distinct
from reference lines; the accompanying table binds each dot to its visit and
calculation source. The chart does not infer an individual percentile from the
drawn line segments. Length/height-based horizontal coordinates use the
calculator's effective length/height in cm. It does not modify recorded scores
or source review flags.

The current native reader and the legacy Book 1 calculated-growth section share
this renderer and the same source and gap text. Results are checked against a
fresh calculation and the visit's snapshot hash before rendering. Chart
citations and measurements retain their source text during localization.

## Coverage and honest gaps

Both sexes have daily birth-to-1856 reference rows for weight, length/height,
BMI and head circumference. Child eligibility follows the calculation contract,
including its under-60-month transition, rather than the extra source rows.
The older published chart tables cover months 61 to 120 for weight and 61 to
228 for height/BMI. The 60-to-61 interval and the final fractional month beyond
those endpoints remain unplotted even when a calculation has supporting rows.
Head circumference has no older reference here. Weight-for-length spans 45 to
110 cm and weight-for-height spans 65 to 120 cm in 0.1 cm steps. Missing dates,
sex, required posture
or oedema status, flagged results and off-scale values produce explicit reasons.

The older weight files are named `hfa-...` by WHO. Their official weight-for-age
page and the `wfa_...` worksheet names establish their identity; filenames alone
are not used to select an indicator. No clinical approval metadata is created.
The head-circumference standards were published in 2007, separately from the
2006 weight/length/height/BMI volume; the manifest retains that distinction.
