"use client";

import { useEffect, useState } from "react";
import { getPlannerRows, type PlannerTableChoice } from "@/lib/api";
import { Button } from "@/components/ui/button";

export function PlannerRowSelector({ value, onChange }: { value: string[]; onChange: (rows: string[]) => void }) {
  const [tables, setTables] = useState<PlannerTableChoice[]>([]);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    let active = true;
    getPlannerRows().then((rows) => {
      if (active) { setTables(rows); setLoading(false); }
    }).catch(() => {
      if (active) { setError("Planner row choices could not be loaded. No rows have been selected automatically."); setLoading(false); }
    });
    return () => { active = false; };
  }, [attempt]);
  return <div className="space-y-3">
    <p className="text-xs text-muted-foreground">Select individual blank rows for this generation. These choices are not saved to the child profile and do not record a schedule, observation or prescription. With no selection, the book reports that no planner rows were selected. The supplied forms are in English.</p>
    <p className="text-xs text-muted-foreground">Food-planning rows are withheld while specialist review is needed. Retrospective records remain separate from a feeding plan.</p>
    {loading && <p role="status">Loading planner rows...</p>}
    {error && <div role="alert"><p>{error}</p><Button type="button" variant="outline" onClick={() => { setError(""); setLoading(true); setAttempt((n) => n + 1); }}>Retry planner rows</Button></div>}
    {tables.map((table) => <fieldset key={table.title} className="space-y-2 rounded border p-2">
      <legend className="px-1 text-xs font-medium">{table.title}</legend>
      <p className="text-xs text-muted-foreground">Fields: {table.header.join("; ")}</p>
      {table.instructions?.map((text) => <p key={text} className="text-xs">{text}</p>)}
      {table.rows.map((row) => <label key={row.id} className="flex items-start gap-2 text-xs">
        <input type="checkbox" checked={value.includes(row.id)} onChange={(event) => onChange(event.target.checked ? [...value, row.id] : value.filter((id) => id !== row.id))} />
        <span>{row.blank_row ? `Blank record ${row.blank_row}` : row.cells.filter(Boolean).join(" / ")}{row.suppressed_under_hold && " (withheld during specialist review)"}</span>
      </label>)}
    </fieldset>)}
  </div>;
}
