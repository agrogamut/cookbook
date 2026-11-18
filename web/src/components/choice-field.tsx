import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";

const EMPTY = "__none__";

export function ChoiceField({ id, label, value, onChange, options, emptyLabel, disabled = false }: {
  id: string;
  label: string;
  value: string;
  onChange: (value: string) => void;
  options: { value: string; label: string }[];
  emptyLabel: string;
  disabled?: boolean;
}) {
  const unlisted = Boolean(value) && !options.some((option) => option.value === value);
  return (
    <div className="min-w-0 space-y-1">
      <Label htmlFor={id} className="text-xs">{label}</Label>
      <Select value={value || EMPTY} onValueChange={(next) => {
        // The native form adapter can emit empty while a loaded option is mounting.
        if (next !== "") onChange(next === EMPTY ? "" : next);
      }} disabled={disabled}>
        <SelectTrigger id={id} className="w-full min-w-0" aria-describedby={unlisted ? `${id}-unlisted` : undefined}>
          <SelectValue placeholder={emptyLabel} />
        </SelectTrigger>
        <SelectContent position="popper" className="max-w-[calc(100vw-2rem)]">
          <SelectItem value={EMPTY}>{emptyLabel}</SelectItem>
          {unlisted && <SelectItem value={value}>{value} (loaded value)</SelectItem>}
          {options.map((option) => <SelectItem key={option.value} value={option.value}>{option.label}</SelectItem>)}
        </SelectContent>
      </Select>
      {unlisted && <p id={`${id}-unlisted`} className="text-xs text-muted-foreground">
        Loaded value is not in the current choices. It is preserved until you change or clear it.
      </p>}
    </div>
  );
}

export function IntegerChoice({ id, label, value, onChange, maximum, emptyLabel, describe }: {
  id: string;
  label: string;
  value: string;
  onChange: (value: string) => void;
  maximum: number;
  emptyLabel: string;
  describe: (value: number) => string;
}) {
  return (
    <div className="min-w-0 space-y-1">
      <Label htmlFor={id} className="text-xs">{label}</Label>
      <select id={id} value={value} onChange={(event) => onChange(event.target.value)}
        className="h-9 w-full min-w-0 rounded-md border border-input bg-background px-3 text-sm text-foreground shadow-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">
        <option value="">{emptyLabel}</option>
        {value && (Number(value) < 1 || Number(value) > maximum) && <option value={value}>{value} (loaded value)</option>}
        {Array.from({ length: maximum }, (_, index) => index + 1).map((number) => (
          <option key={number} value={String(number)}>{describe(number)}</option>
        ))}
      </select>
    </div>
  );
}
