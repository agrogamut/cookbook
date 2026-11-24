import { Badge } from "@/components/ui/badge";
import {
  Select, SelectContent, SelectItem, SelectTrigger, SelectValue,
} from "@/components/ui/select";
import { markerControl } from "@/lib/clinical-marker-control";
import type { ClinicalMarker } from "@/lib/types";

const NONE = "__none__"; // Radix Select forbids an empty-string item value

interface ClinicalFlagsFieldsetProps {
  markers: ClinicalMarker[];
  flags: Record<string, string>;
  onSet: (field: string, value: string) => void;
  onClear: (field: string) => void;
  lockedFields?: string[];
}

export function ClinicalFlagsFieldset({
  markers, flags, onSet, onClear, lockedFields = [],
}: ClinicalFlagsFieldsetProps) {
  const unrepresented = Object.entries(flags).filter(([field, value]) => {
    const marker = markers.find((item) => item.trigger_field === field);
    if (!marker) return true;
    const control = markerControl(marker);
    return control.kind === "inert" || (control.kind === "toggle"
      ? control.value.value !== value
      : !control.values.some((option) => option.value === value));
  });
  function toggle(field: string, value: string) {
    if (flags[field] === value) onClear(field);
    else onSet(field, value);
  }

  return (
    <fieldset className="space-y-1.5">
      <legend className="text-xs uppercase text-muted-foreground">Clinical flags</legend>
      {unrepresented.length > 0 && <div className="space-y-1 text-xs">
        <p>These loaded flags are not offered by the current reference choices. Their exact values are preserved until changed or cleared.</p>
        <ul className="space-y-1">
          {unrepresented.map(([field, value]) => <li key={field} className="flex flex-wrap items-center gap-2">
            <span>{field}: {value || "(empty value)"}</span>
            <button type="button" onClick={() => onClear(field)} aria-label={`Clear loaded flag ${field}`}
              className="rounded underline underline-offset-2 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">Clear flag</button>
          </li>)}
        </ul>
      </div>}
      <div className="flex flex-col gap-1.5">
        {markers.map((m) => {
          const control = markerControl(m);
          const title = `${m.rule_ids} - ${m.engine_actions}`;

          if (control.kind === "inert") {
            return (
              <div key={m.trigger_field} className="flex flex-wrap items-center gap-2 opacity-50" title={title}>
                <Badge variant="outline" className="border-dashed">{m.trigger_field}</Badge>
                <span className="text-xs text-muted-foreground">{control.note}</span>
              </div>
            );
          }

          if (control.kind === "toggle") {
            const on = flags[m.trigger_field] === control.value.value;
            return (
              <div key={m.trigger_field} className="flex flex-wrap items-center gap-2">
                <button
                  type="button"
                  disabled={lockedFields.includes(m.trigger_field)}
                  onClick={() => toggle(m.trigger_field, control.value.value)}
                  title={title}
                  aria-pressed={on}
                  aria-label={m.trigger_field}
                  className="focus-visible:ring-ring w-fit rounded focus-visible:outline-none focus-visible:ring-2 disabled:cursor-not-allowed disabled:opacity-50"
                >
                  <Badge variant={on ? "default" : "outline"}>{m.trigger_field}</Badge>
                </button>
                {m.trigger_field === "Force_Feeding_or_Cue_Issue" && (
                  <span className="text-xs text-muted-foreground">
                    Present includes fixed feeding-cue guidance in English Book 1 while this recorded condition is active.
                  </span>
                )}
                {control.mixedCount > 0 && (
                  <span className="text-xs text-muted-foreground">
                    +{control.mixedCount} recorded value(s) not offered: the engine loads no rule for them
                  </span>
                )}
              </div>
            );
          }

          const current = flags[m.trigger_field] || NONE;
          return (
            <div key={m.trigger_field} className="flex min-w-0 flex-wrap items-center gap-2" title={title}>
              <Badge variant={current !== NONE ? "default" : "outline"}>
                {m.trigger_field}
              </Badge>
              <Select
                disabled={lockedFields.includes(m.trigger_field)}
                value={current}
                onValueChange={(v) => {
                  if (v === "") return;
                  if (v === NONE) onClear(m.trigger_field);
                  else onSet(m.trigger_field, v);
                }}
              >
                <SelectTrigger className="h-7 w-full min-w-0 text-xs" aria-label={m.trigger_field}>
                  <SelectValue placeholder="not set" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={NONE}>not set</SelectItem>
                  {current !== NONE && !control.values.some((option) => option.value === current) && <SelectItem value={current}>{current} (loaded value)</SelectItem>}
                  {control.values.map((v) => (
                    <SelectItem key={v.value} value={v.value}>{v.value}</SelectItem>
                  ))}
                </SelectContent>
              </Select>
              {control.mixedCount > 0 && (
                <span className="text-xs text-muted-foreground">
                  +{control.mixedCount} recorded value(s) not offered: the engine loads no rule for them
                </span>
              )}
            </div>
          );
        })}
      </div>
    </fieldset>
  );
}
