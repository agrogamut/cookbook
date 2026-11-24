"use client";

import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { ChoiceField, IntegerChoice } from "@/components/choice-field";
import { useInputReferences } from "@/hooks/use-input-references";
import { Badge } from "@/components/ui/badge";
import {
  Accordion, AccordionContent, AccordionItem,
} from "@/components/ui/accordion";
import { SectionTrigger, summarise } from "@/components/section-trigger";
import { SuspectedAllergenFieldset } from "./suspected-allergen-fieldset";
import { UnavailableAllergens } from "./unavailable-allergens";
import { ClinicalFlagsFieldset } from "./clinical-flags-fieldset";
import { getProfileEngineInput } from "@/lib/api";
import type { ChildProfile } from "@/lib/types";

interface ProfileFormProps {
  onSubmit: (profile: ChildProfile) => void;
  loading: boolean;
}

export function ProfileForm({ onSubmit, loading }: ProfileFormProps) {
  const [ageMonths, setAgeMonths] = useState<number | "">("");
  const [dietType, setDietType] = useState("");
  const [vegan, setVegan] = useState(false);
  const [allergens, setAllergens] = useState<string[]>([]);
  const [suspectedAllergens, setSuspectedAllergens] = useState<string[]>([]);
  const [specialCare, setSpecialCare] = useState("");
  const [clinicalMarker, setClinicalMarker] = useState("");
  const [clinicalFlags, setClinicalFlags] = useState<Record<string, string>>({});
  const [mealType, setMealType] = useState("");
  const [budgetBand, setBudgetBand] = useState("");
  const [regionCulture, setRegionCulture] = useState("");
  const [cuisineCode, setCuisineCode] = useState("");
  const [maxPrep, setMaxPrep] = useState("");
  const [maxCook, setMaxCook] = useState("");
  const [limit, setLimit] = useState("");

  const references = useInputReferences();
  const { allergens: allergenOptions, markers: markerOptions, enums, regions, cuisines, conditions: specialCareOptions } = references;

  const [loadChildID, setLoadChildID] = useState("");
  const [loadedChildID, setLoadedChildID] = useState("");
  const [loadingProfile, setLoadingProfile] = useState(false);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [loadDropped, setLoadDropped] = useState<string[]>([]);
  const [loadedAsOf, setLoadedAsOf] = useState("");

  // Populates the form from a stored profile, reading the engine-input endpoint rather
  // than the raw profile: that route already applies the stored-to-query conversion, so
  // what lands in the form is exactly what a search would send. Facts the conversion
  // dropped -- growth trends, allergen severity, expired acute conditions -- are shown
  // beneath the control instead of vanishing, so the form is never mistaken for the whole
  // stored record.
  async function handleLoadProfile() {
    const id = loadChildID.trim();
    if (!id || loadingProfile) return;
    setLoadingProfile(true);
    setLoadError(null);
    try {
      const res = await getProfileEngineInput(id);
      const p = res.profile;
      setLoadedChildID(id);
      setAgeMonths(p.age_months);
      setDietType(p.diet_type ?? "");
      setVegan(Boolean(p.vegan));
      setAllergens(p.allergens ?? []);
      setSuspectedAllergens(p.suspected_allergens ?? []);
      setClinicalFlags(p.clinical_flags ?? {});
      setClinicalMarker(p.clinical_marker ?? "");
      setSpecialCare(p.special_care_condition ?? "");
      setRegionCulture(p.region_culture ?? "");
      setCuisineCode(p.cuisine_code ?? "");
      setMealType(p.meal_type ?? "");
      setBudgetBand(p.budget_band ?? "");
      setMaxPrep(p.max_prep_time_min ? String(p.max_prep_time_min) : "");
      setMaxCook(p.max_cook_time_min ? String(p.max_cook_time_min) : "");
      setLimit(p.limit ? String(p.limit) : "");
      setLoadDropped(res.dropped);
      setLoadedAsOf(res.as_of);
    } catch (err) {
      setLoadError(err instanceof Error ? err.message : String(err));
    } finally {
      setLoadingProfile(false);
    }
  }

  function startNewProfile() {
    if (loadingProfile || loading) return;
    setLoadedChildID("");
    setLoadChildID("");
    setLoadedAsOf("");
    setLoadDropped([]);
    setLoadError(null);
    setAgeMonths("");
    setDietType("");
    setVegan(false);
    setAllergens([]);
    setSuspectedAllergens([]);
    setSpecialCare("");
    setClinicalMarker("");
    setClinicalFlags({});
    setMealType("");
    setBudgetBand("");
    setRegionCulture("");
    setCuisineCode("");
    setMaxPrep("");
    setMaxCook("");
    setLimit("");
  }

  function toggleAllergen(group: string) {
    setAllergens((prev) =>
      prev.includes(group) ? prev.filter((g) => g !== group) : [...prev, group]);
  }

  function toggleSuspectedAllergen(group: string) {
    setSuspectedAllergens((prev) =>
      prev.includes(group) ? prev.filter((g) => g !== group) : [...prev, group]);
  }

  // Declaring a group confirmed supersedes any suspicion of it. The fieldset disables a
  // group that is already declared, but an operator can suspect a group first and confirm
  // it afterwards, which leaves both set. Sending both would ask the engine to demote
  // recipes its hard filter has already removed -- harmless, but it makes the step note
  // claim work that did not happen. Resolved at submit rather than in the toggle, so
  // unticking the confirmed allergen restores the suspicion instead of silently losing it.
  const effectiveSuspected = suspectedAllergens.filter((g) => !allergens.includes(g));

  // clinical_flags is Record<field, value> -- one value per field, matching what the
  // engine's triggerFires actually compares. Every setter below sources its value from a
  // loadable ClinicalMarkerValue, never a literal, so a set field is guaranteed to be a
  // value the rule can actually match.
  function setFlag(field: string, value: string) {
    setClinicalFlags((prev) => ({ ...prev, [field]: value }));
  }

  function clearFlag(field: string) {
    setClinicalFlags((prev) => {
      if (!(field in prev)) return prev;
      const next = { ...prev };
      delete next[field];
      return next;
    });
  }

  function handleSubmit(e: React.FormEvent) {
    e.preventDefault();
    if (ageMonths === "" || ageMonths <= 0 || !Number.isInteger(ageMonths) || references.loading || references.error || loading || loadingProfile) return;
    onSubmit({
      child_id: loadedChildID || undefined,
      age_months: Number(ageMonths),
      diet_type: dietType ? (dietType as ChildProfile["diet_type"]) : undefined,
      vegan: vegan || undefined,
      allergens: allergens.length ? allergens : undefined,
      suspected_allergens: effectiveSuspected.length ? effectiveSuspected : undefined,
      special_care_condition: specialCare || undefined,
      clinical_marker: clinicalMarker || undefined,
      clinical_flags: Object.keys(clinicalFlags).length ? clinicalFlags : undefined,
      meal_type: mealType || undefined,
      budget_band: budgetBand ? (budgetBand as ChildProfile["budget_band"]) : undefined,
      region_culture: regionCulture || undefined,
      cuisine_code: cuisineCode || undefined,
      max_prep_time_min: maxPrep ? Number(maxPrep) : undefined,
      max_cook_time_min: maxCook ? Number(maxCook) : undefined,
      limit: limit ? Number(limit) : undefined,
    });
  }

  const enumValues = (key: string) => enums[key] ?? [];
  const label = "text-xs uppercase text-muted-foreground";

  // What each collapsed section is holding. Counted from the same state the submit handler
  // reads, so a badge can never disagree with the query that gets sent.
  const clinicalSet =
    (clinicalMarker ? 1 : 0) + (specialCare ? 1 : 0) + Object.keys(clinicalFlags).length;
  const logisticsSet =
    [mealType, budgetBand, maxPrep, maxCook, limit].filter((v) => v !== "").length;

  return (
    <form onSubmit={handleSubmit} className="flex h-full flex-col font-mono text-sm">
      {references.loading && <p role="status" className="text-xs text-muted-foreground">Loading reference choices...</p>}
      {references.error && <div role="alert" className="space-y-2 text-xs text-destructive">
        <p>{references.error}</p><Button type="button" variant="outline" size="sm" onClick={references.retry}>Retry reference choices</Button>
      </div>}

      <fieldset disabled={loadingProfile || loading} className="min-h-0 min-w-0 flex-1 overflow-y-auto pr-1">
        <Accordion type="multiple" defaultValue={["basics", "allergens"]}>
          <AccordionItem value="stored">
            <SectionTrigger label="Load stored profile"
                            summary={loadedAsOf ? `as of ${loadedAsOf}` : undefined} />
            <AccordionContent className="space-y-1">
              {/* Names the input rather than repeating the section heading above it. It is
                  the field's only accessible name, so it stays a real label. */}
              <label htmlFor="load-child" className={label}>Child id</label>
              <div className="flex gap-1">
                <Input
                  id="load-child" type="text" placeholder="child id"
                  value={loadChildID}
                  onChange={(e) => setLoadChildID(e.target.value)}
                />
                <Button type="button" variant="outline" onClick={handleLoadProfile}>{loadingProfile ? "Loading..." : "Load"}</Button>
                <Button type="button" variant="outline" disabled={loadingProfile || loading} onClick={startNewProfile}>New search profile</Button>
              </div>
              {loadedChildID && <p className="text-xs text-muted-foreground">Linked record: {loadedChildID}. Saved safety history is checked on each search.</p>}
              {loadError && <p className="text-xs text-destructive">{loadError}</p>}
              {loadedAsOf && (
                <p className="text-xs text-muted-foreground">
                  Age derived as of <span className="font-mono">{loadedAsOf}</span>.
                </p>
              )}
              {loadDropped.length > 0 && (
                <div className="text-xs text-muted-foreground">
                  <p>Stored facts that do not reach the engine query:</p>
                  <ul className="list-disc pl-4">
                    {loadDropped.map((d) => <li key={d}>{d}</li>)}
                  </ul>
                </div>
              )}
            </AccordionContent>
          </AccordionItem>

          <AccordionItem value="basics">
            <SectionTrigger label="Basics" summary={summarise(
              ageMonths !== "" && `${ageMonths} mo`, dietType, vegan && "vegan",
            )} />
            <AccordionContent className="space-y-3">
              <IntegerChoice id="age" label="Age (months) *" value={String(ageMonths)}
                onChange={(value) => setAgeMonths(value === "" ? "" : Number(value))} maximum={216}
                emptyLabel="Choose completed months" describe={(months) => `${months} months (${Math.floor(months / 12)} years, ${months % 12} months)`} />
              <p className="text-xs text-muted-foreground">Choices cover the provider age bands through 216 months. Search requires a positive whole number of months. Age orders results; recipes outside the age band can still appear.</p>

              <div className="space-y-1">
                <ChoiceField id="engine-diet" label="Diet type" value={dietType} onChange={setDietType}
                  emptyLabel="No preference" options={enumValues("diet_type").map((v) => ({ value: v.value, label: `${v.value} (${v.count} recipes)` }))} disabled={references.loading || Boolean(references.error)} />
              </div>

              <label className="flex items-start gap-2 text-xs">
                <input type="checkbox" checked={vegan} onChange={(e) => setVegan(e.target.checked)} className="mt-0.5" />
                <span>Vegan - additional to diet type; excludes dairy, fish and animal-protein food groups</span>
              </label>
            </AccordionContent>
          </AccordionItem>

          <AccordionItem value="allergens">
            <SectionTrigger label="Allergens" summary={summarise(
              allergens.length > 0 && `${allergens.length} declared`,
              suspectedAllergens.length > 0 && `${suspectedAllergens.length} suspected`,
            )} />
            <AccordionContent className="space-y-3">
              <fieldset className="space-y-1">
                <legend className={label}>Declared allergens</legend>
                <div className="flex flex-wrap gap-1">
                  {allergenOptions.map((a) => {
                    const on = allergens.includes(a.allergen_group);
                    return (
                      <button
                        key={a.allergen_group}
                        type="button"
                        onClick={() => toggleAllergen(a.allergen_group)}
                        title={a.screens
                          ? `Legacy corpus tag: ${a.corpus_tag}. ${a.note}`
                          : `No direct legacy corpus tag is mapped for this group. Ingredient overrides and current case-source policies may provide screening evidence; coverage is incomplete. Legacy tag mapping note: ${a.note}`}
                        aria-pressed={on}
                        className="focus-visible:ring-ring rounded focus-visible:outline-none focus-visible:ring-2"
                      >
                        <Badge
                          variant={on ? "default" : "outline"}
                          className={a.screens ? "" : "border-dashed opacity-70"}
                        >
                          {a.allergen_group}
                          {!a.screens && " - legacy tag gap"}
                        </Badge>
                      </button>
                    );
                  })}
                </div>
                <UnavailableAllergens options={allergenOptions} selected={allergens} status="confirmed"
                  onRemove={toggleAllergen} />
                <p className="text-xs text-muted-foreground">
                  Dashed groups lack a direct legacy corpus tag. Ingredient overrides and current
                  case-source policies provide separate screening evidence. Tag coverage is incomplete;
                  check recipe ingredients, source evidence and result warnings.
                </p>
              </fieldset>

              <SuspectedAllergenFieldset
                options={allergenOptions}
                selected={suspectedAllergens}
                declared={allergens}
                onToggle={toggleSuspectedAllergen}
              />
            </AccordionContent>
          </AccordionItem>

          <AccordionItem value="clinical">
            <SectionTrigger label="Clinical"
                            summary={clinicalSet > 0 ? `${clinicalSet} set` : undefined} />
            <AccordionContent className="space-y-3">
              <div className="space-y-1">
                <ChoiceField id="engine-target" label="Nutrition target marker" value={clinicalMarker} onChange={setClinicalMarker}
                  emptyLabel="None - age-default ranking" options={references.nutritionMarkers.map((value) => ({ value, label: value.replaceAll("_", " ") }))} disabled={references.loading || Boolean(references.error)} />
                <p className="text-xs text-muted-foreground">Select explicitly for this search. Nothing is inferred from diet, growth or clinical flags. If the selected target does not apply at this age, the engine uses its age default.</p>
              </div>

              {/* Built from special_care_condition_gate, never a hardcoded list, so the picker
                  cannot offer a condition the engine has no row for -- an unknown id is the one
                  thing specialCareGate still rejects, as invalid input rather than as a block.
                  Selecting one neither filters nor ranks: it records the provider's own action,
                  reviewer and stop text in the step list, and the child is ranked like any
                  other. */}
              <div className="space-y-1">
                <ChoiceField id="engine-special-care" label="Special-care condition" value={specialCare} onChange={setSpecialCare}
                  emptyLabel="None declared" options={specialCareOptions.map((c) => ({ value: c.condition_id, label: `${c.condition} (${c.condition_id})` }))} disabled={references.loading || Boolean(references.error)} />
                {/* The reviewer the provider names for this condition, printed verbatim. It is
                    the provider's own requirement, not this console's: nothing here withholds a
                    result waiting for that reviewer, so it reads as muted information rather
                    than as a destructive warning about something that was refused. */}
                {specialCare ? (
                  <p className="text-xs text-muted-foreground">
                    Provider&apos;s named reviewer:{" "}
                    {specialCareOptions.find((c) => c.condition_id === specialCare)?.mandatory_reviewer}
                  </p>
                ) : (
                  <p className="text-xs text-muted-foreground">
                    Selecting a condition records the provider&apos;s row and names the reviewer the provider requires - it does not filter,
                    rank, or hold the result.
                  </p>
                )}
              </div>

              <ClinicalFlagsFieldset
                markers={markerOptions}
                flags={clinicalFlags}
                onSet={setFlag}
                onClear={clearFlag}
              />
              <p className="text-xs text-muted-foreground">
                Clinical flags record matching rules. They do not select a nutrition target;
                use Nutrition target marker above for ranking. Unavailable flags explain
                why no supported choice can be sent.
              </p>
            </AccordionContent>
          </AccordionItem>

          <AccordionItem value="culture">
            <SectionTrigger label="Culture &amp; region"
                            summary={summarise(regionCulture, cuisineCode)} />
            <AccordionContent className="space-y-3">
              <div className="space-y-1">
                <ChoiceField id="engine-region" label="Region" value={regionCulture} onChange={setRegionCulture}
                  emptyLabel="No preference - West Bengal first" options={regions.map((r) => ({ value: r.region_culture, label: `${r.region_culture} (tier ${r.focus_tier})` }))} disabled={references.loading || Boolean(references.error)} />
              </div>

              <div className="space-y-1">
                <ChoiceField id="engine-cuisine" label="Cuisine cluster" value={cuisineCode} onChange={setCuisineCode}
                  emptyLabel="No preference" options={cuisines.map((c) => ({ value: c.culture_code, label: `${c.cuisine_cluster} - ${c.region_culture} (${c.recipe_count} recipes)` }))} disabled={references.loading || Boolean(references.error)} />
              </div>
            </AccordionContent>
          </AccordionItem>

          <AccordionItem value="logistics">
            <SectionTrigger label="Logistics"
                            summary={logisticsSet > 0 ? `${logisticsSet} of 5` : undefined} />
            <AccordionContent className="space-y-3">
              <div className="space-y-1">
                <ChoiceField id="engine-meal" label="Meal type" value={mealType} onChange={setMealType}
                  emptyLabel="No preference" options={enumValues("meal_type").map((v) => ({ value: v.value, label: `${v.value} (${v.count} recipes)` }))} disabled={references.loading || Boolean(references.error)} />
              </div>

              <div className="space-y-1">
                <ChoiceField id="engine-budget" label="Budget band" value={budgetBand} onChange={setBudgetBand}
                  emptyLabel="No preference" options={enumValues("budget_band").map((v) => ({ value: v.value, label: `${v.value} (${v.count} recipes)` }))} disabled={references.loading || Boolean(references.error)} />
              </div>

              <div className="grid grid-cols-2 gap-2">
                <div className="space-y-1">
                  <ChoiceField id="engine-prep" label="Max prep (min)" value={maxPrep} onChange={setMaxPrep}
                  emptyLabel="Any" options={enumValues("prep_time_min").toSorted((a, b) => Number(a.value) - Number(b.value)).map((v) => ({ value: v.value, label: `${v.value} min (${v.count} recipes)` }))} disabled={references.loading || Boolean(references.error)} />
                </div>
                <div className="space-y-1">
                  <ChoiceField id="engine-cook" label="Max cook (min)" value={maxCook} onChange={setMaxCook}
                  emptyLabel="Any" options={enumValues("cook_time_min").toSorted((a, b) => Number(a.value) - Number(b.value)).map((v) => ({ value: v.value, label: `${v.value} min (${v.count} recipes)` }))} disabled={references.loading || Boolean(references.error)} />
                </div>
              </div>

              <IntegerChoice id="limit" label="Result limit" value={limit} onChange={setLimit} maximum={200}
                emptyLabel="Use meal-category default" describe={(count) => `${count} recipes`} />
            </AccordionContent>
          </AccordionItem>
        </Accordion>
      </fieldset>

      {/* Outside the accordion and pinned: a collapsed section must never put Search
          out of reach. */}
      <div className="sticky bottom-0 border-t bg-background pt-3">
        <Button type="submit" disabled={ageMonths === "" || ageMonths <= 0 || loading || loadingProfile || references.loading || Boolean(references.error)} className="w-full">
          {loading ? "Running engine..." : "Search"}
        </Button>
      </div>
    </form>
  );
}
