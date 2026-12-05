import { describe, expect, it } from "vitest";
import { allergenCoverageDescription, allergenCoverageLabel } from "./allergen-coverage";
import type { Allergen } from "./types";

describe("allergen coverage scope", () => {
  const base: Allergen = { allergen_group: "Mustard", corpus_tag: null, screens: true, note: "Limited associations; raw unknowns remain." };
  it("requires scoped evidence instead of trusting a flag or NULL bridge", () => {
    expect(allergenCoverageLabel(base)).toBe("coverage unavailable");
    expect(allergenCoverageDescription(base)).toContain("counts are unavailable");
    expect(allergenCoverageLabel({ ...base, provider_recipe_matches: 89 })).toBe("limited matching evidence");
  });
  it("keeps catalogue and case-only associations outside provider recipe coverage", () => {
    expect(allergenCoverageLabel({ ...base, provider_recipe_matches: 0, catalogue_tag_matches: 5, case_policy_recipe_matches: 2 })).toBe("provider recipe gap");
    expect(allergenCoverageDescription({ ...base, provider_recipe_matches: 89 })).toContain("unknowns remain");
  });
});
