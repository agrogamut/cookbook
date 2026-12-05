"use client";

import { useEffect, useRef, useState } from "react";
import { useBookPhoto } from "@/hooks/use-book-photo";
import { useInputReferences } from "@/hooks/use-input-references";
import { ConditionDetails, emptyTiming, type ConditionTiming } from "@/components/condition-details";
import { PlannerRowSelector } from "@/components/planner-row-selector";
import { ChoiceField } from "@/components/choice-field";
import { AllergenDetails } from "@/components/allergen-details";
import { SuspectedAllergenFieldset } from "@/components/suspected-allergen-fieldset";
import { allergenCoverageDescription, allergenCoverageLabel } from "@/lib/allergen-coverage";
import { UnavailableAllergens } from "@/components/unavailable-allergens";
import {
  GenerateInput, matchProfiles, getProfile, putGrowthMetadata,
} from "@/lib/api";
import type {
  GrowthExactValues, MatchCandidate, StoredProfileAllergen, StoredProfileCondition, StoredProfilePreference, RecordedGrowthPlan,
} from "@/lib/types";
import { ClinicalFlagsFieldset } from "@/components/clinical-flags-fieldset";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Badge } from "@/components/ui/badge";
import {
  Accordion, AccordionContent, AccordionItem,
} from "@/components/ui/accordion";
import { SectionTrigger, summarise } from "@/components/section-trigger";
import { Alert, AlertTitle, AlertDescription } from "@/components/ui/alert";

const field = "space-y-1";

type Photo = { dataUri: string; name: string } | null;

type GrowthRow = {
	measurement_position: string;
	edema: string;
  measured_on: string;
  weight_kg: string;
  height_cm: string;
  head_circumference_cm: string;
  // The three z-scores book1.go's growth trend table reads by name ("weight-for-age",
  // "height-for-age", "BMI-for-age" -- see growthZScores in book1.go). Only weight_for_age_z
  // used to be collected here; the other two were accepted by GenerateInput.growth and
  // stored/printed by profile.GrowthMeasurement, but this form had nowhere to enter them.
  weight_for_age_z: string;
  height_for_age_z: string;
  bmi_for_age_z: string;
  interpretation: string;
  measured_by: string;
};

const emptyGrowth: GrowthRow = {
	measurement_position: "", edema: "",
  measured_on: "", weight_kg: "", height_cm: "", head_circumference_cm: "",
  weight_for_age_z: "", height_for_age_z: "", bmi_for_age_z: "",
  interpretation: "", measured_by: "",
};

const growthNumberKeys = ["weight_kg", "height_cm", "head_circumference_cm", "weight_for_age_z", "height_for_age_z", "bmi_for_age_z"] as const;

function growthFacts(rows: GrowthRow[]): string {
  return JSON.stringify(rows.map((row) => Object.fromEntries(Object.entries(row)
    .filter(([key]) => key !== "measurement_position" && key !== "edema"))));
}
const growthLabels: Record<keyof GrowthRow, string> = {
	measurement_position: "Measurement position", edema: "Edema recorded",
  measured_on: "Measurement date", weight_kg: "Weight (kg)", height_cm: "Height (cm)",
  head_circumference_cm: "Head circumference (cm)", weight_for_age_z: "Weight-for-age z-score",
  height_for_age_z: "Height-for-age z-score", bmi_for_age_z: "BMI-for-age z-score",
  measured_by: "Measured by", interpretation: "Clinician note",
};

function validNumber(value: string): boolean {
  const text = value.trim();
  const display = Number(text);
  return /^[+-]?(?:\d+\.?\d*|\.\d+)(?:e[+-]?\d+)?$/i.test(text)
    && Number.isFinite(display) && (display !== 0 || !/[1-9]/.test(text.split(/e/i)[0]));
}

function exactDecimal(value: string): string | null {
  const text = value.trim();
  if (!text) return null;
  return text.replace(/^\+/, "").replace(/^(-?)\./, "$10.")
    .replace(/^(-?)0+(?=\d)/, "$1").replace(/\.(?=e|$)/i, "");
}

function validDate(value: string): boolean {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(value)) return false;
  const date = new Date(`${value}T00:00:00Z`);
  return Number.isFinite(date.getTime()) && date.toISOString().slice(0, 10) === value;
}

/** num turns a form field into a number the API will accept, or undefined.
 *
 *  undefined, never 0. A blank measurement is one that was not taken, and the book prints a
 *  writing line for it; sending 0 would print a measured value of nothing. */
function num(v: string): number | undefined {
  const t = v.trim();
  if (t === "") return undefined;
  const n = Number(t);
  return Number.isFinite(n) ? n : undefined;
}

function countFilled(...values: string[]): number {
  return values.filter((v) => v.trim() !== "").length;
}

/** One upload slot. All three photographs take the same file, caption and preview, so they
 *  are one component rather than three near-identical blocks -- which is also what lets the
 *  three of them share a single section instead of a third of the form. */
function PhotoRow({
  id, label, hint, photo, caption, error, reading, inputKey, onFile, onCaption, onClear,
}: {
  id: string;
  label: string;
  hint: string;
  photo: Photo;
  caption: string;
  error: string;
  reading: boolean;
  inputKey: number;
  onFile: (f: File) => void;
  onCaption: (v: string) => void;
  onClear: () => void;
}) {
  return (
    <div className="space-y-1 rounded border p-2">
      <div className="flex items-baseline justify-between gap-2">
        <Label htmlFor={id} className="text-xs font-medium">{label}</Label>
        {(photo || error || reading || caption) && (
          <Button type="button" variant="ghost" size="sm" className="h-5 px-1 text-xs"
                  onClick={onClear} aria-label={`Remove ${label.toLowerCase()} attachment`}>
            Remove
          </Button>
        )}
      </div>
      <p className="text-[11px] leading-snug text-muted-foreground">{hint}</p>
      <div className="flex items-center gap-2">
        {photo && (
          // eslint-disable-next-line @next/next/no-img-element
          <img src={photo.dataUri} alt={`${label} preview`}
               className="size-10 shrink-0 rounded border object-cover" />
        )}
        <div className="min-w-0 flex-1 space-y-1">
          <Input key={inputKey} id={id} type="file" accept="image/png,image/jpeg,image/webp"
                 className="h-8 text-xs"
                 onChange={(e) => { const f = e.target.files?.[0]; if (f) onFile(f); }} />
          <Label htmlFor={`${id}-caption`} className="text-xs">{label} caption (optional)</Label>
          <Input id={`${id}-caption`} value={caption} onChange={(e) => onCaption(e.target.value)}
                 className="h-8 text-xs" placeholder="Caption (optional)" />
        </div>
      </div>
      {reading && <p role="status" className="text-xs text-muted-foreground">Reading attachment...</p>}
      {error && <p role="alert" className="text-xs text-destructive">{error}</p>}
    </div>
  );
}

function storedLanguage(id: string | undefined): string {
  if (!id) return "";
  const normalized = id.trim().toLowerCase();
  if (["bn", "bengali", "bangla"].includes(normalized)) return "bn";
  if (["hi", "hindi"].includes(normalized)) return "hi";
  return ["en", "english"].includes(normalized) ? "en" : id;
}

export function ChildInputForm({
  busy, onGenerate, initialChild, onChildReplacement, onDraftChange,
}: {
  busy: boolean;
  onGenerate: (input: GenerateInput) => void;
  initialChild?: { display_name: string; date_of_birth: string };
  onChildReplacement?: () => void;
  onDraftChange?: () => void;
}) {
  const [name, setName] = useState(initialChild?.display_name ?? "");
  const [dob, setDob] = useState(initialChild?.date_of_birth ?? "");
  const [caseId, setCaseId] = useState("");
  const [motherName, setMotherName] = useState("");
  const [matches, setMatches] = useState<MatchCandidate[]>([]);
  const [matchedIdentity, setMatchedIdentity] = useState("");
  const [dismissedIdentity, setDismissedIdentity] = useState("");
  const identityKey = JSON.stringify([caseId, name, dob, motherName]);
  const [loadMatchError, setLoadMatchError] = useState("");
  const [loadingRecord, setLoadingRecord] = useState(false);
  const identityRef = useRef(identityKey);
  const loadSequence = useRef(0);
  useEffect(() => { identityRef.current = identityKey; }, [identityKey]);
  // Set just before loadMatch rewrites caseId/name/dob/motherName -- the debounce effect's
  // own dependency array -- so that self-triggered effect run can be told apart from the
  // operator actually typing and skipped instead of re-querying and re-showing the banner
  // the operator just dismissed by loading it.
  const justLoadedRef = useRef(false);
  const [sex, setSex] = useState("");
  const [language, setLanguage] = useState("");
  const [region, setRegion] = useState("");
  const [cuisine, setCuisine] = useState("");
  const [diet, setDiet] = useState("");
  const [vegan, setVegan] = useState(false);
  const [religiousRestriction, setReligiousRestriction] = useState("");
  const [budget, setBudget] = useState("");
  const [maxPrep, setMaxPrep] = useState("");
  const [maxCook, setMaxCook] = useState("");
  const [confirmed, setConfirmed] = useState<string[]>([]);
  const [suspected, setSuspected] = useState<string[]>([]);
  const [loadedAllergens, setLoadedAllergens] = useState<StoredProfileAllergen[]>([]);
  const [loadedConditions, setLoadedConditions] = useState<StoredProfileCondition[]>([]);
  const [loadedPreferences, setLoadedPreferences] = useState<StoredProfilePreference[]>([]);
  const [missingHistory, setMissingHistory] = useState(false);
  const [conditionTiming, setConditionTiming] = useState<Record<string, ConditionTiming>>({});
  const [validationErrors, setValidationErrors] = useState<string[]>([]);
  const [openSections, setOpenSections] = useState(["child", "practice", "allergies"]);
  const [specialCare, setSpecialCare] = useState("");
  const [clinicalMarker, setClinicalMarker] = useState("");
  const [plannerRows, setPlannerRows] = useState<string[]>([]);
  const [toiletTrainingSelected, setToiletTrainingSelected] = useState(false);
  const [foodRefusalSelected, setFoodRefusalSelected] = useState(false);
  const [bedWettingSelected, setBedWettingSelected] = useState(false);
  const [recoverySelected, setRecoverySelected] = useState(false);
  const [clinicalFlags, setClinicalFlags] = useState<Record<string, string>>({});
  const [growth, setGrowth] = useState<GrowthRow[]>([]);
  const [growthRevision, setGrowthRevision] = useState("");
  const [savedGrowthFacts, setSavedGrowthFacts] = useState("");
  const [savedGrowthIdentity, setSavedGrowthIdentity] = useState("");
  const [savingGrowth, setSavingGrowth] = useState(false);
  const [growthSaveStatus, setGrowthSaveStatus] = useState("");
  const [growthPlan, setGrowthPlan] = useState<RecordedGrowthPlan>({});
  const frontPhoto = useBookPhoto();
  const backPhoto = useBookPhoto();
  const prescription = useBookPhoto();
  const [loadedChildID, setLoadedChildID] = useState<string | null>(null);
  const [attachmentNotice, setAttachmentNotice] = useState("");

  useEffect(() => { onDraftChange?.(); }, [onDraftChange, name, dob, caseId, motherName,
    sex, language, region, cuisine, diet, vegan, religiousRestriction, budget, maxPrep,
    maxCook, confirmed, suspected, loadedAllergens, loadedConditions, conditionTiming, specialCare, clinicalMarker, plannerRows, toiletTrainingSelected, foodRefusalSelected, bedWettingSelected, recoverySelected,
    clinicalFlags, growth, growthPlan, frontPhoto.photo, frontPhoto.caption, backPhoto.photo,
    backPhoto.caption, prescription.photo, prescription.caption]);

  const references = useInputReferences();
  const { regions, cuisines, allergens, enums, conditions, markers: markerOptions } = references;

  // Debounced: fires 500ms after the operator stops typing, so a check doesn't fire on
  // every keystroke. Fires on a case id alone, or once name+date-of-birth+mother's-name are
  // ALL filled in -- matching profile.FindMatches's own rule that name+dob alone is never
  // enough. Cleared and never fired again once the operator explicitly dismisses a
  // suggestion for the current inputs, so accepting "this is a new child" does not re-show
  // the same banner on every keystroke afterward.
  useEffect(() => {
    // loadMatch just rewrote these same four fields to load a chosen record -- that is a
    // self-triggered run of this effect, not the operator typing, so skip it entirely rather
    // than resetting dismissedMatch and re-querying to find (and re-show a banner for) the
    // very record the operator just loaded.
    if (justLoadedRef.current) {
      justLoadedRef.current = false;
      return;
    }
    if (!caseId && !(name && dob && motherName)) {
      return;
    }
    let active = true;
    const handle = setTimeout(() => {
      matchProfiles({
        case_id: caseId || undefined,
        display_name: name || undefined,
        mother_name: motherName || undefined,
        date_of_birth: dob || undefined,
      })
        .then((found) => {
          if (!active) return;
          setMatches(found);
          setMatchedIdentity(identityKey);
          setLoadMatchError("");
        })
        .catch(() => { if (active) { setMatches([]); setMatchedIdentity(identityKey); } }); // A failed check is not itself an error worth surfacing --
        // it only means the suggestion banner does not appear, and generation proceeds exactly
        // as it does when there genuinely is no match.
    }, 500);
    return () => { active = false; clearTimeout(handle); };
  }, [caseId, name, dob, motherName, identityKey]);

  async function loadMatch(childID: string) {
    const request = ++loadSequence.current;
    const identity = identityKey;
    setLoadingRecord(true);
    let p;
    try {
      p = await getProfile(childID);
    } catch {
      if (request !== loadSequence.current) return;
      setLoadingRecord(false);
      setLoadMatchError("Could not load this record. Try again.");
      return;
    }
    if (request !== loadSequence.current) return;
    setLoadingRecord(false);
    if (identity !== identityRef.current) {
      setLoadMatchError("The form changed while the record loaded. Select the matching record again.");
      return;
    }
    if (loadedChildID !== childID) {
      onChildReplacement?.();
      frontPhoto.clear();
      backPhoto.clear();
      prescription.clear();
      setSpecialCare("");
      setClinicalMarker("");
      setClinicalFlags({});
      setConditionTiming({});
      setLoadedConditions(p.conditions ?? []);
      setLoadedPreferences(p.preferences ?? []);
      setMissingHistory(p.growth === undefined || p.conditions === undefined);
      setGrowthPlan(p.growth_plan ?? {});
      const loadedGrowth = (p.growth ?? []).map((row) => Object.fromEntries(
        Object.keys(emptyGrowth).map((key) => [key, String(
          row.exact_values && growthNumberKeys.some((numberKey) => numberKey === key)
            ? row.exact_values[key as keyof GrowthExactValues] ?? ""
            : row[key as keyof typeof row] ?? "",
        )]),
      ) as GrowthRow);
      setGrowth(loadedGrowth);
      setGrowthRevision(p.growth_revision ?? "");
      setSavedGrowthFacts(growthFacts(loadedGrowth));
      setSavedGrowthIdentity(JSON.stringify([p.case_id ?? "", p.display_name ?? "", p.date_of_birth, p.mother_name ?? ""]));
      setGrowthSaveStatus("");
      setAttachmentNotice("Attachments and captions were cleared for the selected saved child. Select documents for this child.");
    }
    setPlannerRows([]);
    setToiletTrainingSelected(false);
    setFoodRefusalSelected(false);
    setBedWettingSelected(false);
    setRecoverySelected(false);
    setLoadedChildID(childID);
    justLoadedRef.current = true;
    setName(p.display_name ?? "");
    setDob(p.date_of_birth);
    setSex(p.sex ?? "");
    setLanguage(storedLanguage(p.language_id));
    setRegion(p.region_culture ?? "");
    setCuisine(p.cuisine_code ?? "");
    setDiet(p.diet_type ?? "");
    setVegan(Boolean(p.vegan));
    setReligiousRestriction(p.religious_restriction ?? "");
    setBudget(p.budget_band ?? "");
    setMaxPrep(p.max_prep_time_min ? String(p.max_prep_time_min) : "");
    setMaxCook(p.max_cook_time_min ? String(p.max_cook_time_min) : "");
    setCaseId(p.case_id ?? "");
    setMotherName(p.mother_name ?? "");
    setLoadedAllergens(p.allergens);
    setConfirmed(p.allergens.filter((a) => a.status === "confirmed").map((a) => a.group));
    setSuspected(p.allergens.filter((a) => a.status === "suspected").map((a) => a.group));
    setValidationErrors([]);
    setLoadMatchError("");
    setMatches([]);
    setDismissedIdentity(identityKey);
  }

  function differentChild() {
    setGrowthPlan({});
    setPlannerRows([]);
    setToiletTrainingSelected(false);
    setFoodRefusalSelected(false);
    setBedWettingSelected(false);
    setRecoverySelected(false);
    onChildReplacement?.();
    setClinicalMarker("");
    loadSequence.current++;
    setLoadingRecord(false);
    setLoadMatchError("");
    if (loadedChildID) {
      setSex("");
      setLanguage("");
      setRegion("");
      setCuisine("");
      setDiet("");
      setVegan(false);
      setReligiousRestriction("");
      setBudget("");
      setMaxPrep("");
      setMaxCook("");
      setConfirmed([]);
      setSuspected([]);
      setSpecialCare("");
      setClinicalFlags({});
      setConditionTiming({});
      setGrowth([]);
      frontPhoto.clear();
      backPhoto.clear();
      prescription.clear();
      setAttachmentNotice("Started a different child. Previous profile details and attachments were cleared. Identity fields remain as entered.");
    }
    setLoadedChildID(null);
    setLoadedAllergens([]);
    setLoadedConditions([]);
    setLoadedPreferences([]);
    setMissingHistory(false);
    setValidationErrors([]);
    setDismissedIdentity(identityKey);
  }

  function toggle(list: string[], set: (v: string[]) => void, value: string) {
    set(list.includes(value) ? list.filter((v) => v !== value) : [...list, value]);
  }

  // clinical_flags is Record<field, value> -- one value per field, matching what the engine's
  // triggerFires actually compares. Mirrors ProfileForm's own setFlag/clearFlag exactly, so
  // the same marker behaves identically from either screen.
  function setFlag(field: string, value: string) {
    if (clinicalFlags[field] !== value) setConditionTiming((current) => ({ ...current, [field]: emptyTiming }));
    setClinicalFlags((prev) => ({ ...prev, [field]: value }));
  }

  function clearFlag(field: string) {
    setConditionTiming((current) => ({ ...current, [field]: emptyTiming }));
    setClinicalFlags((prev) => {
      if (!(field in prev)) return prev;
      const next = { ...prev };
      delete next[field];
      return next;
    });
  }

  function allergenRow(group: string, status: string): StoredProfileAllergen {
    return { ...(loadedAllergens.find((row) => row.group === group) ?? { group, source: "" }), status };
  }

  const declarations = [
    ...confirmed.map((group) => allergenRow(group, "confirmed")),
    ...suspected.filter((group) => !confirmed.includes(group)).map((group) => allergenRow(group, "suspected")),
    ...loadedAllergens.filter((row) => row.status === "resolved" && !confirmed.includes(row.group) && !suspected.includes(row.group)),
  ];

  function changeAllergen(row: StoredProfileAllergen) {
    setLoadedAllergens((current) => [...current.filter((item) => item.group !== row.group), row]);
    setConfirmed((current) => [...current.filter((group) => group !== row.group), ...(row.status === "confirmed" ? [row.group] : [])]);
    setSuspected((current) => [...current.filter((group) => group !== row.group), ...(row.status === "suspected" ? [row.group] : [])]);
  }

  function removeAllergen(group: string) {
    setLoadedAllergens((current) => current.filter((row) => row.group !== group));
    setConfirmed((current) => current.filter((value) => value !== group));
    setSuspected((current) => current.filter((value) => value !== group));
  }

  function submit() {
    if (busy || loadingRecord || references.loading || references.error || frontPhoto.reading || backPhoto.reading || prescription.reading || frontPhoto.error || backPhoto.error || prescription.error) return;
    const errors: string[] = [];
    for (const row of declarations) {
      if (!row.source) errors.push(`Choose the recorded source for the ${row.group} declaration. The API requires a source; none has been assumed.`);
    }
    if (!validDate(dob)) errors.push("Enter a valid date of birth.");
    else if (dob > new Date().toISOString().slice(0, 10)) errors.push("Date of birth cannot be in the future.");
    growth.forEach((g, index) => {
      if (!Object.values(g).some((value) => value.trim())) return;
      if (!validDate(g.measured_on)) errors.push(`Visit ${index + 1}: enter a valid measurement date or remove this visit.`);
      for (const key of growthNumberKeys) {
        if (g[key].trim() && !validNumber(g[key])) errors.push(`Visit ${index + 1}: ${growthLabels[key]} must be a finite decimal within the book display range. The value has not been submitted.`);
      }
    });
    const hasGrowthPlan = Boolean(growthPlan.target?.trim() || growthPlan.target_date || growthPlan.plan?.trim());
    if (hasGrowthPlan && (!growthPlan.recorded_by?.trim() || !growthPlan.source?.trim())) {
      errors.push("Recorded growth plans require the recorded author and source.");
    }
    if (growthPlan.target_date && !validDate(growthPlan.target_date)) errors.push("Enter a valid recorded growth target date.");
    if (!hasGrowthPlan && (growthPlan.recorded_by?.trim() || growthPlan.source?.trim())) errors.push("Enter a recorded target, date or plan, or clear the growth plan attribution.");
    const selectedConditions = [
      ...(specialCare ? [["Special_Care_Condition", specialCare]] : []),
      ...Object.entries(clinicalFlags),
    ];
    for (const [field] of selectedConditions) {
      const timing = conditionTiming[field] ?? emptyTiming;
      if (timing.class !== "acute") continue;
      if (timing.onset_date && !validDate(timing.onset_date)) errors.push(`${field}: enter a valid onset date.`);
      if (timing.expires_after_days && (!/^\d+$/.test(timing.expires_after_days) || !Number.isSafeInteger(Number(timing.expires_after_days)))) errors.push(`${field}: expiry must be a whole number of days or blank.`);
    }
    if (errors.length) {
      setValidationErrors(errors);
      setOpenSections((sections) => [...new Set([...sections, "child", "allergies", "growth", "clinical"])]);
      return;
    }
    const input: GenerateInput = {
      child_id: loadedChildID || undefined,
      clinical_marker: clinicalMarker || undefined,
      planner_rows: plannerRows.length ? plannerRows : undefined,
      toilet_training_selected: toiletTrainingSelected || undefined,
      food_refusal_selected: foodRefusalSelected || undefined,
      bed_wetting_selected: bedWettingSelected || undefined,
      recovery_selected: recoverySelected || undefined,
      date_of_birth: dob,
      display_name: name || undefined,
      case_id: caseId || undefined,
      mother_name: motherName || undefined,
      sex: sex || undefined,
      language_id: language || undefined,
      region_culture: region || undefined,
      cuisine_code: cuisine || undefined,
      diet_type: diet || undefined,
      vegan: vegan || undefined,
      religious_restriction: religiousRestriction || undefined,
      budget_band: budget || undefined,
      max_prep_time_min: num(maxPrep),
      max_cook_time_min: num(maxCook),
      allergens: declarations,
      photo_data_uri: frontPhoto.photo?.dataUri,
      photo_caption: frontPhoto.caption || undefined,
      parents_photo_data_uri: backPhoto.photo?.dataUri,
      parents_photo_caption: backPhoto.caption || undefined,
      prescription_photo_data_uri: prescription.photo?.dataUri,
      prescription_photo_caption: prescription.caption || undefined,
    };
    const conditionRows = selectedConditions.map(([trigger_field, flag_value]) => {
      const timing = conditionTiming[trigger_field] ?? emptyTiming;
      return {
        trigger_field, flag_value, class: timing.class || undefined,
        onset_date: timing.class === "acute" ? timing.onset_date || undefined : undefined,
        expires_after_days: timing.class === "acute" ? num(timing.expires_after_days) : undefined,
      };
    });
    if (loadedConditions.length || conditionRows.length) input.conditions = [...loadedConditions, ...conditionRows];
    const rows = growth
      .filter((g) => g.measured_on.trim() !== "")
      .map((g) => ({
        measured_on: g.measured_on,
		measurement_position: (g.measurement_position || null) as "recumbent" | "standing" | null,
		edema: g.edema === "" ? null : g.edema === "true",
        exact_values: Object.fromEntries(growthNumberKeys.map((key) => [key, exactDecimal(g[key])])) as GrowthExactValues,
        interpretation: g.interpretation || undefined,
        measured_by: g.measured_by || undefined,
      }));
    if (rows.length > 0) input.growth = rows;
    if (hasGrowthPlan) input.growth_plan = growthPlan;
    if (new Blob([JSON.stringify(input)]).size > 16 * 1024 * 1024) {
      setValidationErrors(["The combined request exceeds 16 MB after image encoding. Remove or reduce an attachment and try again."]);
      setOpenSections((sections) => [...new Set([...sections, "photographs"])]);
      return;
    }
    setValidationErrors([]);
    onGenerate(input);
  }

  const childFilled = countFilled(caseId, name, dob, sex, language, motherName);
  const practiceFilled = countFilled(region, cuisine, diet, budget, religiousRestriction, maxPrep, maxCook)
    + (vegan ? 1 : 0);
  const allergySummary = summarise(
    confirmed.length > 0 && `${confirmed.length} confirmed`,
    suspected.some((g) => !confirmed.includes(g)) && `${suspected.filter((g) => !confirmed.includes(g)).length} suspected`,
  );
  const clinicalCount = loadedConditions.length + (specialCare ? 1 : 0) + (clinicalMarker ? 1 : 0) + Object.keys(clinicalFlags).length;
  const growthVisits = growth.filter((g) => g.measured_on.trim() !== "").length;
  const photoCount = [frontPhoto.photo, backPhoto.photo, prescription.photo].filter(Boolean).length;

  function growthCell(i: number, key: keyof GrowthRow) {
    return (v: string) => {
      setGrowthSaveStatus("");
      setGrowth(growth.map((r, j) => (j === i ? { ...r, [key]: v } : r)));
    };
  }

  async function saveGrowthMetadata() {
    if (!loadedChildID || !growthRevision || identityKey !== savedGrowthIdentity || growthFacts(growth) !== savedGrowthFacts) return;
    const childID = loadedChildID;
    const sequence = loadSequence.current;
    setSavingGrowth(true);
    setGrowthSaveStatus("");
    try {
      const result = await putGrowthMetadata(childID, growthRevision, growth.map((row) => ({
        measured_on: row.measured_on, measurement_position: row.measurement_position || null,
        edema: row.edema === "" ? null : row.edema === "true",
      })));
      if (sequence !== loadSequence.current) return;
      setGrowthRevision(result.growth_revision);
      setGrowthSaveStatus("Position and edema saved for these visits.");
    } catch (error) {
      if (sequence === loadSequence.current) setGrowthSaveStatus(error instanceof Error ? error.message : "Could not save growth metadata. Reload the saved child before retrying.");
    } finally {
      setSavingGrowth(false);
    }
  }

  return (
    // The form owns its own scroll so the Generate action can sit outside it. An operator
    // running twenty consultations an hour should never have to scroll past three optional
    // uploads to reach the button that does the work.
    <form onSubmit={(event) => { event.preventDefault(); submit(); }} noValidate className="@container flex h-full flex-col">
      <div className="min-h-0 flex-1 space-y-3 overflow-y-auto pr-2">
        {references.loading && <p role="status" className="text-xs text-muted-foreground">Loading reference choices...</p>}
        {references.error && <div role="alert" className="space-y-2 text-xs text-destructive">
          <p>{references.error}</p><Button type="button" variant="outline" size="sm" onClick={references.retry}>Retry reference choices</Button>
        </div>}
        {loadingRecord && <p role="status" className="text-xs text-muted-foreground">Loading saved child...</p>}
        {loadMatchError && <p role="alert" className="text-xs text-destructive">{loadMatchError}</p>}
        {loadedChildID && <p className="text-xs text-muted-foreground">Loaded saved child {loadedChildID}. Changes affect this generation. The separate growth action saves position and edema for existing visits.</p>}
        {missingHistory && <p role="status" className="text-xs text-destructive">This server did not return growth or condition history. Those missing records cannot be included automatically. Enter the current details before generating.</p>}
        {loadedPreferences.length > 0 && <div className="space-y-1 text-xs text-muted-foreground">
          <p>Saved ingredient preferences are not accepted by inline book generation and will not affect this request:</p>
          <ul>{loadedPreferences.map((row, index) => <li key={index}>{row.ingredient_id}: {row.kind}{row.entered_by ? `; recorded by ${row.entered_by}` : ""}</li>)}</ul>
        </div>}
        {attachmentNotice && <p role="status" className="text-xs text-muted-foreground">{attachmentNotice}</p>}
        {matches.length > 0 && matchedIdentity === identityKey && dismissedIdentity !== identityKey && (
          <Alert>
            <AlertTitle>
              {matches.length === 1 ? "This may already be a saved child" : `${matches.length} possible matches found`}
            </AlertTitle>
            <AlertDescription className="space-y-2">
              {matches.map((m) => (
                <div key={m.child_id} className="flex flex-wrap items-center justify-between gap-2">
                  <span className="font-mono text-xs">
                    {m.child_id} {m.case_id && `· case ${m.case_id}`} · {m.display_name} · DOB {m.date_of_birth}
                  </span>
                  <Button type="button" size="sm" variant="outline" onClick={() => loadMatch(m.child_id)}>
                    Load this record
                  </Button>
                </div>
              ))}
              <Button type="button" size="sm" variant="ghost" onClick={differentChild}>
                This is a different child
              </Button>
            </AlertDescription>
          </Alert>
        )}

        {/* Open by default: the three sections every consultation fills. The rest start shut
            with their counts showing, because most children have no special-care condition,
            no measurement taken today and no photograph to attach. */}
        <Accordion type="multiple" value={openSections} onValueChange={setOpenSections}>
          <AccordionItem value="child">
            <SectionTrigger label="Child"
                            summary={childFilled > 0 ? `${childFilled} of 6` : undefined} />
            <AccordionContent className="grid gap-3 @min-[26rem]:grid-cols-2">
              <div className={field}>
                <Label htmlFor="g-case-id">Case ID</Label>
                <Input id="g-case-id" value={caseId} onChange={(e) => setCaseId(e.target.value)}
                       placeholder="clinic/case number, if any" className="font-mono" />
              </div>
              <div className={field}>
                <Label htmlFor="g-name">Name</Label>
                <Input id="g-name" value={name} onChange={(e) => setName(e.target.value)}
                       placeholder="as it should print" />
              </div>
              <div className={field}>
                {/* The one required field: every book states the child's age, and an age with no
                    birth date behind it would be a number with no source. */}
                <Label htmlFor="g-dob">Date of birth <span className="text-destructive">*</span></Label>
                <Input id="g-dob" type="date" className="font-mono" value={dob}
                       onChange={(e) => setDob(e.target.value)} />
              </div>
              <ChoiceField id="g-sex" label="Sex" value={sex} onChange={setSex}
                emptyLabel="Not recorded" options={["male", "female", "other"].map((value) => ({ value, label: value }))} disabled={references.loading || Boolean(references.error)} />
              <div className={field}>
                <ChoiceField id="g-lang" label="Language" value={language} onChange={setLanguage}
                  emptyLabel="Default - English" options={[{ value: "en", label: "English" }, { value: "bn", label: "Bengali" }, { value: "hi", label: "Hindi" }]} />
                {language && !["en", "bn", "hi"].includes(language) && <p className="text-xs text-muted-foreground">The recorded language is preserved. This renderer supports English, Bengali and Hindi; this value prints in English unless you choose a supported language.</p>}
              </div>
              <div className={field}>
                <Label htmlFor="g-mother">Mother&apos;s name</Label>
                <Input id="g-mother" value={motherName} onChange={(e) => setMotherName(e.target.value)}
                       placeholder="for matching an existing record" />
              </div>
            </AccordionContent>
          </AccordionItem>

          <AccordionItem value="practice">
            <SectionTrigger label="Food practice and place"
                            summary={practiceFilled > 0 ? `${practiceFilled} of 8` : undefined} />
            <AccordionContent className="grid gap-3 @min-[26rem]:grid-cols-2">
              <ChoiceField id="g-region" label="Region" value={region} onChange={setRegion}
                emptyLabel="No preference - West Bengal first" options={regions.map((r) => ({ value: r.region_culture, label: `${r.region_culture} (tier ${r.focus_tier})` }))} disabled={references.loading || Boolean(references.error)} />
              <ChoiceField id="g-cuisine" label="Cuisine" value={cuisine} onChange={setCuisine}
                emptyLabel="No preference" options={cuisines.map((c) => ({ value: c.culture_code, label: `${c.cuisine_cluster} - ${c.region_culture} (${c.recipe_count} recipes)` }))} disabled={references.loading || Boolean(references.error)} />
              <ChoiceField id="g-diet" label="Diet" value={diet} onChange={setDiet}
                emptyLabel="No preference" options={(enums.diet_type ?? []).map((v) => ({ value: v.value, label: `${v.value} (${v.count} recipes)` }))} disabled={references.loading || Boolean(references.error)} />
              <ChoiceField id="g-budget" label="Budget band" value={budget} onChange={setBudget}
                emptyLabel="No preference" options={(enums.budget_band ?? []).map((v) => ({ value: v.value, label: `${v.value} (${v.count} recipes)` }))} disabled={references.loading || Boolean(references.error)} />
              <div className={field}>
                <Label htmlFor="g-religious">Religious/cultural restriction</Label>
                <Input id="g-religious" value={religiousRestriction}
                       onChange={(e) => setReligiousRestriction(e.target.value)}
                       aria-describedby="g-religious-note" />
                <p id="g-religious-note" className="text-xs text-muted-foreground">This request field is not used to select or print recipes and is not saved by generation. Check the recipes against the family’s stated restriction.</p>
              </div>
              <ChoiceField id="g-prep" label="Max prep (min)" value={maxPrep} onChange={setMaxPrep}
                emptyLabel="Any" options={(enums.prep_time_min ?? []).toSorted((a, b) => Number(a.value) - Number(b.value)).map((v) => ({ value: v.value, label: `${v.value} min (${v.count} recipes)` }))} disabled={references.loading || Boolean(references.error)} />
              <ChoiceField id="g-cook" label="Max cook (min)" value={maxCook} onChange={setMaxCook}
                emptyLabel="Any" options={(enums.cook_time_min ?? []).toSorted((a, b) => Number(a.value) - Number(b.value)).map((v) => ({ value: v.value, label: `${v.value} min (${v.count} recipes)` }))} disabled={references.loading || Boolean(references.error)} />
              <label className="flex items-start gap-2 text-xs @min-[26rem]:col-span-2">
                <input type="checkbox" checked={vegan} onChange={(e) => setVegan(e.target.checked)}
                       className="mt-0.5" />
                <span>Vegan - additional to diet type; excludes dairy, fish and animal-protein food groups</span>
              </label>
            </AccordionContent>
          </AccordionItem>

          <AccordionItem value="allergies">
            <SectionTrigger label="Allergies" summary={allergySummary} />
            <AccordionContent className="space-y-3">
              <div className="space-y-1">
                <p id="g-confirmed-label" className="text-xs">Confirmed allergens - excludes tagged recipes</p>
                <div role="group" aria-labelledby="g-confirmed-label" className="flex flex-wrap gap-1">
                  {allergens.map((a) => (
                    <button key={a.allergen_group} type="button"
                            onClick={() => toggle(confirmed, setConfirmed, a.allergen_group)}
                            aria-pressed={confirmed.includes(a.allergen_group)} title={allergenCoverageDescription(a)}
                            className="rounded focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">
                      <Badge variant={confirmed.includes(a.allergen_group) ? "destructive" : "outline"}>
                        {a.allergen_group}{" - " + allergenCoverageLabel(a)}
                      </Badge>
                    </button>
                  ))}
                </div>
              </div>
              <UnavailableAllergens options={allergens} selected={confirmed} status="confirmed"
                onRemove={(group) => setConfirmed((current) => current.filter((value) => value !== group))} />
              <p className="text-xs text-muted-foreground">Choose the recorded source for each new declaration. Severity may remain unrecorded. Loaded declarations keep their details until you explicitly change or remove them. Provider recipe gaps, case-source policies and fallback ingredient coverage are separate. Matching evidence is incomplete and does not establish allergen-free results. The engine reports declared provider coverage gaps after generation.</p>
              <SuspectedAllergenFieldset options={allergens} selected={suspected} declared={confirmed}
                onToggle={(group) => toggle(suspected, setSuspected, group)} />
              {declarations.map((row) => <AllergenDetails key={row.group} row={row}
                onChange={changeAllergen} onRemove={() => removeAllergen(row.group)} />)}
            </AccordionContent>
          </AccordionItem>

          <AccordionItem value="clinical">
            <SectionTrigger label="Clinical"
                            summary={clinicalCount > 0 ? `${clinicalCount} set` : undefined} />
            <AccordionContent className="space-y-3">
              <ChoiceField id="g-target" label="Nutrition target marker" value={clinicalMarker} onChange={setClinicalMarker}
                emptyLabel="None - age-default ranking" options={references.nutritionMarkers.map((value) => ({ value, label: value.replaceAll("_", " ") }))}
                disabled={references.loading || Boolean(references.error)} />
              <p className="text-xs text-muted-foreground">Optional, for this generation only and not saved. Nothing is inferred from diet, growth or clinical flags. If the selected target does not apply at this age, the engine uses its age default and reports the reason with the books.</p>
              {loadedConditions.length > 0 && <div className="space-y-2 text-xs">
                <p>Saved conditions included exactly as recorded. Remove an individual row before entering a changed value below; no classification or expiry is inferred. Specialist target IDs are retained as metadata and do not select the nutrition target.</p>
                {loadedConditions.map((row, index) => <div key={index} className="space-y-1 rounded border p-2">
                  <p>{row.trigger_field}: {row.flag_value}; class {row.class || "not recorded"}; onset {row.onset_date || "not recorded"}; expiry {row.expires_after_days === undefined ? "not recorded" : `${row.expires_after_days} days`}{row.specialist_target_id ? `; specialist target ${row.specialist_target_id}` : ""}{row.entered_by ? `; recorded by ${row.entered_by}` : ""}</p>
                  <Button type="button" size="sm" variant="outline" aria-label={`Remove saved condition ${index + 1}: ${row.trigger_field}`}
                    onClick={() => setLoadedConditions((current) => current.filter((_, at) => at !== index))}>Remove from this request</Button>
                </div>)}
              </div>}
              <div className={field}>
                <ChoiceField id="g-sc" label="Special-care condition" value={specialCare} onChange={(value) => { setSpecialCare(value); setConditionTiming((current) => ({ ...current, Special_Care_Condition: emptyTiming })); }}
                  emptyLabel="None declared" options={conditions.map((c) => ({ value: c.condition_id, label: `${c.condition} (${c.condition_id})` }))}
                  disabled={references.loading || Boolean(references.error) || loadedConditions.some((row) => row.trigger_field === "Special_Care_Condition")} />
                {/* The reviewer the provider names for this condition, printed verbatim.
                    Nothing here withholds a result waiting for that reviewer -- it records the
                    provider's own action, reviewer and stop text in the step list, and the
                    child is ranked like any other. */}
                {specialCare && (
                  <p className="text-xs text-muted-foreground">
                    Provider&apos;s named reviewer:{" "}
                    {conditions.find((c) => c.condition_id === specialCare)?.mandatory_reviewer}
                  </p>
                )}
              </div>
              {/* The other 27 clinical_rule_master domains (anemia/iron risk, growth
                  faltering, and so on) -- distinct from Special-care condition above, which is
                  only the six STOP-REVIEW archetypes. Both feed the same profile.Stored
                  Conditions list a generated book reads. */}
              <ClinicalFlagsFieldset
                markers={markerOptions}
                flags={clinicalFlags}
                onSet={setFlag}
                onClear={clearFlag}
                lockedFields={loadedConditions.map((row) => row.trigger_field)}
              />
              <p className="text-xs text-muted-foreground">Clinical flags record the selected rules and can affect recipe notes. They do not select a nutrition target. Without an explicit marker above, books use the age-default target.</p>
              {[...(specialCare ? [["Special_Care_Condition", specialCare]] : []), ...Object.entries(clinicalFlags)].map(([field, value]) => (
                <ConditionDetails key={field} field={field} value={value} timing={conditionTiming[field] ?? emptyTiming}
                  onChange={(timing) => setConditionTiming((current) => ({ ...current, [field]: timing }))} />
              ))}
            </AccordionContent>
          </AccordionItem>

          <AccordionItem value="forms">
            <SectionTrigger label="Optional blank forms" summary={plannerRows.length || toiletTrainingSelected || foodRefusalSelected || bedWettingSelected || recoverySelected ? `${plannerRows.length} planner rows; ${[toiletTrainingSelected, foodRefusalSelected, bedWettingSelected, recoverySelected].filter(Boolean).length} topics` : "None selected"} />
            <AccordionContent className="space-y-3">
              <label className="flex items-start gap-2 text-xs">
                <input type="checkbox" checked={toiletTrainingSelected} onChange={(event) => setToiletTrainingSelected(event.target.checked)} />
                <span>Include toilet-training guidance and forms for this generation</span>
              </label>
              <p className="text-xs text-muted-foreground">This independent choice does not record readiness or training progress. Selecting a planner toilet-log row does not select toilet training.</p>
              <label className="flex items-start gap-2 text-xs">
                <input type="checkbox" checked={foodRefusalSelected} onChange={(event) => setFoodRefusalSelected(event.target.checked)} />
                <span>Include picky-eating / food-refusal forms for this generation</span>
              </label>
              <label className="flex items-start gap-2 text-xs">
                <input type="checkbox" checked={bedWettingSelected} onChange={(event) => setBedWettingSelected(event.target.checked)} />
                <span>Include the bed-wetting topic for this generation</span>
              </label>
              <label className="flex items-start gap-2 text-xs">
                <input type="checkbox" checked={recoverySelected} onChange={(event) => setRecoverySelected(event.target.checked)} />
                <span>Include recovery information for this generation</span>
              </label>
              <p className="text-xs text-muted-foreground">These topic choices do not establish a diagnosis, prescription or completed assessment.</p>
              <PlannerRowSelector value={plannerRows} onChange={setPlannerRows} />
            </AccordionContent>
          </AccordionItem>

          <AccordionItem value="growth">
            <SectionTrigger
              label="Growth measurements"
              summary={growthVisits > 0 ? `${growthVisits} visit${growthVisits === 1 ? "" : "s"}` : undefined}
            />
            <AccordionContent className="space-y-2">
              <p className="text-xs text-muted-foreground">Exact entered decimals are retained in this request. Book displays use rounded measurements: growth tables print one decimal place, and summary height prints whole centimetres. Printed values are not the full measurement record.</p>
              <p className="text-xs text-muted-foreground">WHO calculations use the recorded birth date, sex and visit date. Weight-based calculations require edema explicitly absent; height-based calculations require measurement position. Leave unknown observations blank. Entered z-scores remain separate.</p>
              {loadedChildID && <div className="space-y-1">
                <Button type="button" variant="outline" size="sm" onClick={saveGrowthMetadata}
                  disabled={busy || savingGrowth || !growthRevision || growth.length === 0 || identityKey !== savedGrowthIdentity || growthFacts(growth) !== savedGrowthFacts}>
                  {savingGrowth ? "Saving growth metadata..." : "Save position and edema to saved visits"}
                </Button>
                <p className="text-xs text-muted-foreground">Saving applies only to existing, unchanged visit records. New visits and changes to measurements apply to this generation.</p>
                {growthSaveStatus && <p role="status" className="text-xs">{growthSaveStatus}</p>}
              </div>}
              <fieldset className="space-y-2 border p-3">
                <legend className="text-xs font-medium">Recorded growth target and plan (optional)</legend>
                <p className="text-xs text-muted-foreground">Copy the recorded wording and units. Book 1 includes only supplied fields, with their author and source. These entries apply to this generation only.</p>
                {([
                  ["target", "Recorded growth target", 600],
                  ["target_date", "Recorded target date", 10],
                  ["plan", "Recorded measurement plan", 2000],
                  ["recorded_by", "Recorded by", 200],
                  ["source", "Recorded source", 500],
                ] as const).map(([key, label, limit]) => (
                  <div key={key} className={field}>
                    <Label htmlFor={`growth-plan-${key}`} className="text-xs">{label}</Label>
                    {key === "plan" || key === "target" ? (
                      <textarea id={`growth-plan-${key}`} className="w-full rounded-md border p-2 text-sm" rows={2} maxLength={limit}
                        value={growthPlan[key] ?? ""} onChange={(event) => setGrowthPlan({ ...growthPlan, [key]: event.target.value })} />
                    ) : (
                      <Input id={`growth-plan-${key}`} type={key === "target_date" ? "date" : "text"} maxLength={limit}
                        value={growthPlan[key] ?? ""} onChange={(event) => setGrowthPlan({ ...growthPlan, [key]: event.target.value })} />
                    )}
                  </div>
                ))}
                <Button type="button" variant="outline" size="sm" onClick={() => setGrowthPlan({})}>Clear recorded growth plan</Button>
              </fieldset>
              {growth.length === 0 && (
                <p className="text-xs text-muted-foreground">
                  None recorded. The growth page prints only if there is at least one measurement.
                </p>
              )}
              {growth.map((g, i) => (
                <fieldset key={i} disabled={savingGrowth} className="grid min-w-0 gap-2 rounded border p-2 @min-[26rem]:grid-cols-2">
                  <legend className="px-1 text-xs">Visit {i + 1}</legend>
                  {(Object.keys(growthLabels) as (keyof GrowthRow)[]).map((key) => (
                    <div key={key} className="min-w-0 space-y-1">
                      <Label htmlFor={`growth-${i}-${key}`} className="text-xs">{growthLabels[key]} (visit {i + 1})</Label>
                      {key === "measurement_position" || key === "edema" ? (
						<select id={`growth-${i}-${key}`} className="h-9 w-full rounded-md border bg-background px-2 text-xs"
							value={g[key]} onChange={(event) => growthCell(i, key)(event.target.value)}>
							<option value="">Unknown / not recorded</option>
							{key === "measurement_position" ? <><option value="recumbent">Lying down (length)</option><option value="standing">Standing (height)</option></> :
								<><option value="false">Absent</option><option value="true">Present</option></>}
						</select>
					  ) : <Input id={`growth-${i}-${key}`} type={key === "measured_on" ? "date" : "text"}
                        inputMode={growthNumberKeys.some((numberKey) => numberKey === key) ? "decimal" : undefined}
                        className="font-mono" value={g[key]}
                        onChange={(event) => growthCell(i, key)(event.target.value)} />}
                    </div>
                  ))}
                  <Button type="button" variant="outline" size="sm" className="@min-[26rem]:col-span-2"
                    onClick={() => setGrowth(growth.filter((_, j) => j !== i))}>Remove visit {i + 1}</Button>
                </fieldset>
              ))}
              <Button type="button" variant="outline" size="sm"
                      disabled={savingGrowth}
                      onClick={() => setGrowth([...growth, { ...emptyGrowth }])}>
                Add a visit
              </Button>
            </AccordionContent>
          </AccordionItem>

          {/* One section for all three uploads. They were three, each with its own heading,
              file input, caption and preview, and together they ran a third of the form's
              height for content that is optional on every book. */}
          <AccordionItem value="photographs">
            <SectionTrigger
              label="Photographs"
              summary={photoCount > 0 ? `${photoCount} of 3` : undefined}
            />
            <AccordionContent className="space-y-2">
              <PhotoRow
                id="g-photo" label="Front cover"
                hint="Child photograph in Book 1's identity module, fitted without cropping."
                photo={frontPhoto.photo} caption={frontPhoto.caption} error={frontPhoto.error}
                reading={frontPhoto.reading} inputKey={frontPhoto.inputKey}
                onFile={frontPhoto.read} onCaption={frontPhoto.setCaption} onClear={frontPhoto.clear}
              />
              <PhotoRow
                id="g-parents-photo" label="Back cover"
                hint="Parent photograph in Book 1's closing module, fitted without cropping."
                photo={backPhoto.photo} caption={backPhoto.caption} error={backPhoto.error}
                reading={backPhoto.reading} inputKey={backPhoto.inputKey}
                onFile={backPhoto.read} onCaption={backPhoto.setCaption} onClear={backPhoto.clear}
              />
              <PhotoRow
                id="g-rx-photo" label="Prescription"
                hint="An existing prescription scan, appended to Book 1 as a separately numbered annex. The template's prescription and signature fields stay blank. This attachment is not interpreted by the recipe engine."
                photo={prescription.photo} caption={prescription.caption} error={prescription.error}
                reading={prescription.reading} inputKey={prescription.inputKey}
                onFile={prescription.read} onCaption={prescription.setCaption} onClear={prescription.clear}
              />
            </AccordionContent>
          </AccordionItem>
        </Accordion>
      </div>

      <div className="shrink-0 space-y-1 border-t bg-background pt-3">
        {validationErrors.length > 0 && <div role="alert" className="text-xs text-destructive"><ul className="list-disc pl-4">{validationErrors.map((error) => <li key={error}>{error}</li>)}</ul></div>}
        <Button type="submit" disabled={!dob || busy || loadingRecord || references.loading || Boolean(references.error) || frontPhoto.reading || backPhoto.reading || prescription.reading || Boolean(frontPhoto.error || backPhoto.error || prescription.error)} className="w-full">
          {busy ? "Generating…" : "Generate both books"}
        </Button>
        {!dob && (
          <p className="text-xs text-muted-foreground">
            A date of birth is needed: every book states the child&apos;s age.
          </p>
        )}
      </div>
    </form>
  );
}
