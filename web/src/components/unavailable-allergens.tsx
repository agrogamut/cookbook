import type { Allergen } from "@/lib/types";

export function UnavailableAllergens({ options, selected, status, onRemove }: {
  options: Allergen[];
  selected: string[];
  status: "confirmed" | "suspected";
  onRemove: (group: string) => void;
}) {
  const missing = selected.filter((group) => !options.some((option) => option.allergen_group === group));
  if (!missing.length) return null;
  return (
    <div className="space-y-1 text-xs">
      <p>These saved {status} declarations are absent from the current reference choices. They remain in the request until removed. Verify the recorded name before changing a declaration.</p>
      <ul className="space-y-1">
        {missing.map((group) => <li key={group} className="flex flex-wrap items-center gap-2">
          <span>{group} (not in current reference)</span>
          <button type="button" onClick={() => onRemove(group)} aria-label={`Remove ${status} declaration ${group}`}
            className="rounded underline underline-offset-2 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">Remove declaration</button>
        </li>)}
      </ul>
    </div>
  );
}
