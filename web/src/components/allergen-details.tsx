import { ChoiceField } from "@/components/choice-field";
import type { StoredProfileAllergen } from "@/lib/types";

export function AllergenDetails({ row, onChange, onRemove }: {
  row: StoredProfileAllergen;
  onChange: (row: StoredProfileAllergen) => void;
  onRemove: () => void;
}) {
  const id = `allergen-${encodeURIComponent(row.group)}`;
  return (
    <fieldset className="min-w-0 space-y-2 rounded border p-2">
      <legend className="px-1 text-xs">{row.group} declaration</legend>
      <ChoiceField id={`${id}-status`} label={`${row.group} status`} value={row.status}
        onChange={(status) => status ? onChange({ ...row, status }) : onRemove()}
        emptyLabel="Remove from this request"
        options={["confirmed", "suspected", "resolved"].map((value) => ({ value, label: value }))} />
      <ChoiceField id={`${id}-source`} label={`${row.group} source (required)`} value={row.source ?? ""}
        onChange={(source) => onChange({ ...row, source })} emptyLabel="Choose the recorded source"
        options={[{ value: "parent_reported", label: "Parent reported" }, { value: "clinician_documented", label: "Clinician documented" }]} />
      <ChoiceField id={`${id}-severity`} label={`${row.group} recorded severity`} value={row.severity ?? ""}
        onChange={(severity) => onChange({ ...row, severity: severity || undefined })} emptyLabel="Not recorded"
        options={["mild", "systemic"].map((value) => ({ value, label: value }))} />
      <p className="text-xs text-muted-foreground">
        Last reaction: {row.last_reaction_on || "not recorded"}. Entered by: {row.entered_by || "not recorded"}.
        {" "}These recorded details are retained. Status, source and severity are never inferred from an attachment.
      </p>
    </fieldset>
  );
}
