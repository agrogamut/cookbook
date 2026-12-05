import { Badge } from "@/components/ui/badge";
import type { Allergen } from "@/lib/types";
import { allergenCoverageDescription, allergenCoverageLabel } from "@/lib/allergen-coverage";
import { UnavailableAllergens } from "./unavailable-allergens";

interface SuspectedAllergenFieldsetProps {
  options: Allergen[];
  selected: string[];
  declared: string[];
  onToggle: (group: string) => void;
}

export function SuspectedAllergenFieldset({
  options, selected, declared, onToggle,
}: SuspectedAllergenFieldsetProps) {
  const anyDeclared = declared.some((d) => options.some((o) => o.allergen_group === d));

  return (
    <fieldset className="space-y-1">
      <legend className="text-xs uppercase text-muted-foreground">
        Suspected allergens
      </legend>
      <div className="flex flex-wrap gap-1">
        {options.map((a) => {
          const isDeclared = declared.includes(a.allergen_group);
          const on = selected.includes(a.allergen_group);
          return (
            <button
              key={a.allergen_group}
              type="button"
              disabled={isDeclared}
              onClick={() => { if (!isDeclared) onToggle(a.allergen_group); }}
              title={isDeclared
                ? "Already declared confirmed; that declaration takes precedence over suspicion"
                : allergenCoverageDescription(a)}
              aria-pressed={on}
              className="focus-visible:ring-ring rounded focus-visible:outline-none focus-visible:ring-2 disabled:cursor-not-allowed disabled:opacity-40"
            >
              <Badge
                variant={on ? "secondary" : "outline"}
                className={a.provider_recipe_matches ? "" : "border-dashed opacity-70"}
              >
                {a.allergen_group}
                {" - " + allergenCoverageLabel(a)}
              </Badge>
            </button>
          );
        })}
      </div>
      <UnavailableAllergens options={options} selected={selected.filter((group) => !declared.includes(group))}
        status="suspected" onRemove={onToggle} />
      <p className="text-xs text-muted-foreground">
        Known matches to suspected allergens rank down without exclusion. The provider&apos;s AS-002
        marks a suspected allergy <span className="font-mono">hard_block = N</span>. For a
        confirmed allergy use the confirmed declarations above. Screening coverage is
        reported by the engine with the results. Fallback ingredients require separate
        coverage and exclude both confirmed and suspected matches. Matching evidence
        does not establish complete tagging or allergen-free results.
      </p>
      {anyDeclared && (
        <p className="text-xs text-muted-foreground">
          Greyed groups are already declared confirmed above.
        </p>
      )}
    </fieldset>
  );
}
