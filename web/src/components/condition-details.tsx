import { ChoiceField } from "@/components/choice-field";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

export type ConditionTiming = { class: string; onset_date: string; expires_after_days: string };
export const emptyTiming: ConditionTiming = { class: "", onset_date: "", expires_after_days: "" };

export function ConditionDetails({ field, value, timing, onChange }: {
  field: string;
  value: string;
  timing: ConditionTiming;
  onChange: (timing: ConditionTiming) => void;
}) {
  const id = `condition-${field}`;
  return (
    <fieldset className="min-w-0 space-y-2 rounded border p-2">
      <legend className="px-1 text-xs">{field}: {value}</legend>
      <ChoiceField id={`${id}-class`} label={`${field} classification`} value={timing.class}
        onChange={(value) => onChange({ ...timing, class: value })} emptyLabel="Not recorded"
        options={["acute", "chronic", "congenital"].map((value) => ({ value, label: value }))} />
      {timing.class === "acute" && <>
        <div className="space-y-1">
          <Label htmlFor={`${id}-onset`} className="text-xs">{field} onset date (if recorded)</Label>
          <Input id={`${id}-onset`} type="date" value={timing.onset_date}
            onChange={(event) => onChange({ ...timing, onset_date: event.target.value })} />
        </div>
        <div className="space-y-1">
          <Label htmlFor={`${id}-expiry`} className="text-xs">{field} recorded expiry window (days)</Label>
          <Input id={`${id}-expiry`} inputMode="numeric" value={timing.expires_after_days}
            onChange={(event) => onChange({ ...timing, expires_after_days: event.target.value })} />
        </div>
        <p className="text-xs text-muted-foreground">Copy the recorded window exactly. No window is assumed; missing onset or expiry means the engine keeps the flag and reports that its timing could not be checked.</p>
      </>}
      {!timing.class && <p className="text-xs text-muted-foreground">No classification is inferred. Without acute timing, this flag has no automatic expiry.</p>}
    </fieldset>
  );
}
