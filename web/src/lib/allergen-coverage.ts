import type { Allergen } from "./types";

export function allergenCoverageLabel(a: Allergen): string {
  if (a.provider_recipe_matches === undefined) return "coverage unavailable";
  return a.provider_recipe_matches > 0 ? "limited matching evidence" : "provider recipe gap";
}

export function allergenCoverageDescription(a: Allergen): string {
  if (a.provider_recipe_matches === undefined) {
    return "Scoped coverage counts are unavailable. A tag or screening flag alone does not establish complete screening. Review source evidence and result warnings.";
  }
  return a.note;
}
