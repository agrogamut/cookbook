import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { ChildInputForm } from "./child-input-form";
import { matchProfiles, getProfile, putGrowthMetadata, getAllergens, getEnums, getClinicalMarkers, getNutritionMarkers } from "@/lib/api";
import type { MatchCandidate, StoredProfile } from "@/lib/types";

// ChildInputForm loads reference vocabularies on mount, same as ProfileForm; mocking
// the whole api module keeps the test off the network. matchProfiles and getProfile are the
// two calls this test actually drives, so they're left as bare vi.fn()s configured per test.
vi.mock("@/lib/api", () => ({
  getRegions: vi.fn(() => Promise.resolve([])),
  getCuisines: vi.fn(() => Promise.resolve([])),
  getAllergens: vi.fn(() => Promise.resolve([])),
  getEnums: vi.fn(() => Promise.resolve({})),
  getSpecialCareConditions: vi.fn(() => Promise.resolve([])),
  getClinicalMarkers: vi.fn(() => Promise.resolve([])),
  getNutritionMarkers: vi.fn(() => Promise.resolve([])),
  getPlannerRows: vi.fn(() => Promise.resolve([{
    title: "2. Daily Schedule", header: ["Time", "Activity", "Planned details", "Completed / Actual details"], instructions: [],
    rows: [{ id: "wf61e882-t81-r5", cells: ["Breakfast", "Meal", "", ""], suppressed_under_hold: true }],
  }])),
  matchProfiles: vi.fn(),
  getProfile: vi.fn(),
  putGrowthMetadata: vi.fn(),
}));

const candidate: MatchCandidate = {
  child_id: "MG-C-00042",
  case_id: "CASE-1",
  display_name: "Aarav Sen",
  date_of_birth: "2022-05-01",
  last_touched: "2026-08-01T00:00:00Z",
};

const storedProfile: StoredProfile = {
  child_id: "MG-C-00042",
  case_id: "CASE-1",
  mother_name: "Priya Sen",
  display_name: "Aarav Sen",
  date_of_birth: "2022-05-01",
  sex: "male",
  allergens: [],
};

afterEach(() => vi.unstubAllGlobals());

async function choose(label: string, option: string) {
  screen.getByRole("combobox", { name: label }).focus();
  await userEvent.keyboard("{ArrowDown}");
  await userEvent.click(await screen.findByRole("option", { name: option }));
}

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((done) => { resolve = done; });
  return { promise, resolve };
}

function deferredReaders() {
  const readers: { result: string; onload: (() => void) | null; abort: () => void }[] = [];
  vi.stubGlobal("FileReader", class {
    result = "data:image/png;base64,b2xk";
    onload: (() => void) | null = null;
    onerror: (() => void) | null = null;
    abort = vi.fn();
    readAsDataURL() { readers.push(this); }
  });
  return readers;
}

describe("ChildInputForm", () => {
  it("preserves unknown growth metadata, explicitly saves absent, and clears back to unknown", async () => {
    const generate = vi.fn();
    vi.mocked(matchProfiles).mockResolvedValue([candidate]);
    vi.mocked(getProfile).mockResolvedValue({ ...storedProfile, growth_revision: "original", conditions: [], growth: [{ measured_on: "2026-10-01", weight_kg: 12.3 }] });
    vi.mocked(putGrowthMetadata).mockResolvedValue({ growth_revision: "updated" });
    render(<ChildInputForm busy={false} onGenerate={generate} />);
    await userEvent.type(screen.getByLabelText("Case ID"), "CASE-1");
    await userEvent.click(await screen.findByRole("button", { name: "Load this record" }));
    await screen.findByText(/Loaded saved child/);
    await userEvent.click(screen.getByRole("button", { name: /^Growth measurements/ }));
    const position = screen.getByLabelText("Measurement position (visit 1)");
    const edema = screen.getByLabelText("Edema recorded (visit 1)");
    expect(position).toHaveValue("");
    expect(edema).toHaveValue("");
    await userEvent.selectOptions(position, "standing");
    await userEvent.selectOptions(edema, "false");
    await userEvent.click(screen.getByRole("button", { name: "Save position and edema to saved visits" }));
    await screen.findByText("Position and edema saved for these visits.");
    expect(putGrowthMetadata).toHaveBeenLastCalledWith(candidate.child_id, "original", [{ measured_on: "2026-10-01", measurement_position: "standing", edema: false }]);
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate.mock.lastCall?.[0].growth[0]).toEqual(expect.objectContaining({ measurement_position: "standing", edema: false }));
    await userEvent.selectOptions(position, "");
    await userEvent.selectOptions(edema, "");
    await userEvent.click(screen.getByRole("button", { name: "Save position and edema to saved visits" }));
    await screen.findByText("Position and edema saved for these visits.");
    expect(putGrowthMetadata).toHaveBeenLastCalledWith(candidate.child_id, "updated", [{ measured_on: "2026-10-01", measurement_position: null, edema: null }]);
    fireEvent.change(screen.getByLabelText("Weight (kg) (visit 1)"), { target: { value: "13" } });
    expect(screen.getByRole("button", { name: "Save position and edema to saved visits" })).toBeDisabled();
  });

  it("submits recorded growth wording with provenance and omits a cleared plan", async () => {
    const generate = vi.fn();
    const changed = vi.fn();
    render(<ChildInputForm busy={false} onGenerate={generate} onDraftChange={changed} initialChild={{ display_name: "Test Child", date_of_birth: "2023-02-28" }} />);
    await userEvent.click(screen.getByRole("button", { name: /Growth measurements/ }));
    fireEvent.change(screen.getByLabelText("Recorded growth target"), { target: { value: "Recorded 12.50 kg goal" } });
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate).not.toHaveBeenCalled();
    expect(screen.getByText("Recorded growth plans require the recorded author and source.")).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("Recorded target date"), { target: { value: "2027-01-02" } });
    fireEvent.change(screen.getByLabelText("Recorded measurement plan"), { target: { value: "Original line one.\nOriginal line two." } });
    fireEvent.change(screen.getByLabelText("Recorded by"), { target: { value: "Supplied author" } });
    changed.mockClear();
    fireEvent.change(screen.getByLabelText("Recorded source"), { target: { value: "Consultation note" } });
    await waitFor(() => expect(changed).toHaveBeenCalled());
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate.mock.lastCall?.[0].growth_plan).toEqual({ target: "Recorded 12.50 kg goal", target_date: "2027-01-02", plan: "Original line one.\nOriginal line two.", recorded_by: "Supplied author", source: "Consultation note" });
    await userEvent.click(screen.getByRole("button", { name: "Clear recorded growth plan" }));
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate.mock.lastCall?.[0].growth_plan).toBeUndefined();
  });

  it("loads the recorded plan and clears it when starting a different child", async () => {
    const plan = { plan: "Original follow-up wording", recorded_by: "Recorded author", source: "Original note" };
    vi.mocked(getProfile).mockResolvedValueOnce({ ...storedProfile, growth: [], conditions: [], growth_plan: plan });
    render(<ChildInputForm busy={false} onGenerate={vi.fn()} initialChild={{ display_name: "", date_of_birth: "2023-02-28" }} />);
    await userEvent.type(screen.getByLabelText("Case ID"), "CASE-1");
    await userEvent.click(await screen.findByRole("button", { name: "Load this record" }));
    await userEvent.click(screen.getByRole("button", { name: /Growth measurements/ }));
    expect(await screen.findByLabelText("Recorded measurement plan")).toHaveValue(plan.plan);
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "Different child" } });
    await userEvent.click(await screen.findByRole("button", { name: "This is a different child" }, { timeout: 2000 }));
    expect(screen.getByLabelText("Recorded measurement plan")).toHaveValue("");
    expect(screen.getByLabelText("Recorded source")).toHaveValue("");
  });
  it("uses only explicit per-generation form choices and clears them after a successful record change", async () => {
    const generate = vi.fn();
    render(<ChildInputForm busy={false} onGenerate={generate} initialChild={{ display_name: "Test Child", date_of_birth: "2023-02-28" }} />);
    await waitFor(() => expect(screen.getByRole("button", { name: "Generate both books" })).toBeEnabled());
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate.mock.lastCall?.[0]).toEqual(expect.objectContaining({ planner_rows: undefined, toilet_training_selected: undefined, food_refusal_selected: undefined, bed_wetting_selected: undefined, recovery_selected: undefined }));
    await userEvent.click(screen.getByRole("button", { name: /Optional blank forms/ }));
    await userEvent.click(await screen.findByRole("checkbox", { name: /Breakfast \/ Meal/ }));
    await userEvent.click(screen.getByRole("checkbox", { name: /Include toilet-training guidance/ }));
    await userEvent.click(screen.getByRole("checkbox", { name: /Include picky-eating/ }));
    await userEvent.click(screen.getByRole("checkbox", { name: /Include the bed-wetting topic/ }));
    await userEvent.click(screen.getByRole("checkbox", { name: /Include recovery information/ }));
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate.mock.lastCall?.[0]).toEqual(expect.objectContaining({ planner_rows: ["wf61e882-t81-r5"], toilet_training_selected: true, food_refusal_selected: true, bed_wetting_selected: true, recovery_selected: true }));
    await userEvent.type(screen.getByLabelText("Case ID"), "CASE-1");
    vi.mocked(getProfile).mockRejectedValueOnce(new Error("unavailable"));
    await userEvent.click(await screen.findByRole("button", { name: "Load this record" }));
    expect(await screen.findByText("Could not load this record. Try again.")).toBeInTheDocument();
    expect(screen.getByRole("checkbox", { name: /Breakfast \/ Meal/ })).toBeChecked();
    expect(screen.getByRole("checkbox", { name: /Include the bed-wetting topic/ })).toBeChecked();
    expect(screen.getByRole("checkbox", { name: /Include recovery information/ })).toBeChecked();
    await userEvent.click(screen.getByRole("button", { name: "Load this record" }));
    await waitFor(() => expect(screen.getByLabelText("Name")).toHaveValue(storedProfile.display_name));
    expect(screen.getByRole("checkbox", { name: /Breakfast \/ Meal/ })).not.toBeChecked();
    expect(screen.getByRole("checkbox", { name: /Include toilet-training guidance/ })).not.toBeChecked();
    expect(screen.getByRole("checkbox", { name: /Include picky-eating/ })).not.toBeChecked();
    expect(screen.getByRole("checkbox", { name: /Include the bed-wetting topic/ })).not.toBeChecked();
    expect(screen.getByRole("checkbox", { name: /Include recovery information/ })).not.toBeChecked();
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate.mock.lastCall?.[0]).toEqual(expect.objectContaining({ planner_rows: undefined, toilet_training_selected: undefined, food_refusal_selected: undefined, bed_wetting_selected: undefined, recovery_selected: undefined }));
  });

  it("clears generation choices when staff explicitly start a different child", async () => {
    const generate = vi.fn();
    render(<ChildInputForm busy={false} onGenerate={generate} initialChild={{ display_name: "Test Child", date_of_birth: "2023-02-28" }} />);
    await userEvent.click(screen.getByRole("button", { name: /Optional blank forms/ }));
    await userEvent.click(await screen.findByRole("checkbox", { name: /Breakfast \/ Meal/ }));
    await userEvent.click(screen.getByRole("checkbox", { name: /Include picky-eating/ }));
    await userEvent.type(screen.getByLabelText("Case ID"), "CASE-1");
    await userEvent.click(await screen.findByRole("button", { name: "This is a different child" }));
    expect(screen.getByRole("checkbox", { name: /Breakfast \/ Meal/ })).not.toBeChecked();
    expect(screen.getByRole("checkbox", { name: /Include picky-eating/ })).not.toBeChecked();
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate.mock.lastCall?.[0].planner_rows).toBeUndefined();
    expect(generate.mock.lastCall?.[0].food_refusal_selected).toBeUndefined();
  });
  it.each([["Bengali", "bn", "{End}{ArrowUp}{Enter}"], ["Hindi", "hi", "{End}{Enter}"]])("submits the %s code from the supplied-master languages", async (label, code, keys) => {
    const onGenerate = vi.fn();
    const originalScroll = HTMLElement.prototype.scrollIntoView;
    HTMLElement.prototype.scrollIntoView = vi.fn();
    try {
      render(<ChildInputForm busy={false} onGenerate={onGenerate} initialChild={{ display_name: "Test Child", date_of_birth: "2023-02-28" }} />);
      const language = screen.getByRole("combobox", { name: "Language" });
      expect(language).toHaveTextContent("English");
      language.focus();
      await userEvent.keyboard("{ArrowDown}");
      expect(screen.getAllByRole("option").map((option) => option.textContent)).toEqual(["Default - English", "English", "Bengali", "Hindi"]);
      await userEvent.keyboard(keys);
      await waitFor(() => expect(language).toHaveTextContent(label));
      await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
      expect(onGenerate).toHaveBeenCalledWith(expect.objectContaining({ language_id: code }));
    } finally {
      HTMLElement.prototype.scrollIntoView = originalScroll;
    }
  });

  it("prefills a registered child without inventing the mother's identity", async () => {
    render(<ChildInputForm busy={false} onGenerate={() => {}} initialChild={{ display_name: "Test Child", date_of_birth: "2023-02-28" }} />);
    await waitFor(() => expect(screen.getByLabelText("Name")).toHaveValue("Test Child"));
    expect(screen.getByLabelText(/date of birth/i)).toHaveValue("2023-02-28");
    expect(screen.getByLabelText(/mother's name/i)).toHaveValue("");
  });
  beforeEach(() => {
    vi.clearAllMocks();
    HTMLElement.prototype.scrollIntoView = vi.fn();
    vi.mocked(getAllergens).mockResolvedValue([]);
    vi.mocked(getEnums).mockResolvedValue({});
    vi.mocked(getClinicalMarkers).mockResolvedValue([]);
    vi.mocked(getNutritionMarkers).mockResolvedValue([]);
    vi.mocked(matchProfiles).mockResolvedValue([candidate]);
    vi.mocked(getProfile).mockResolvedValue(storedProfile);
  });

  it("uses the server nutrition markers only after explicit selection and allows clearing", async () => {
    vi.mocked(getNutritionMarkers).mockResolvedValue(["iron_deficiency"]);
    const generate = vi.fn();
    render(<ChildInputForm busy={false} onGenerate={generate} initialChild={{ display_name: "Test Child", date_of_birth: "2023-02-28" }} />);
    await waitFor(() => expect(screen.getByRole("button", { name: "Generate both books" })).toBeEnabled());
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate.mock.lastCall?.[0].clinical_marker).toBeUndefined();
    await userEvent.click(screen.getByRole("button", { name: /^Clinical/ }));
    expect(screen.getByText(/Optional, for this generation only and not saved/)).toBeInTheDocument();
    screen.getByRole("combobox", { name: "Nutrition target marker" }).focus();
    await userEvent.keyboard("{ArrowDown}");
    expect(screen.getAllByRole("option").map((option) => option.textContent)).toEqual(["None - age-default ranking", "iron deficiency"]);
    await userEvent.click(screen.getByRole("option", { name: "iron deficiency" }));
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate.mock.lastCall?.[0].clinical_marker).toBe("iron_deficiency");
    await choose("Nutrition target marker", "None - age-default ranking");
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate.mock.lastCall?.[0].clinical_marker).toBeUndefined();
  });

  it("omits an unanswered vegan declaration and sends only an explicit selected value", async () => {
    const generate = vi.fn();
    render(<ChildInputForm busy={false} onGenerate={generate} initialChild={{ display_name: "Test Child", date_of_birth: "2023-02-28" }} />);
    const submit = screen.getByRole("button", { name: "Generate both books" });
    await waitFor(() => expect(submit).toBeEnabled());
    await userEvent.click(submit);
    expect(JSON.parse(JSON.stringify(generate.mock.lastCall?.[0]))).not.toHaveProperty("vegan");
    const checkbox = screen.getByRole("checkbox", { name: /^Vegan/ });
    await userEvent.click(checkbox);
    await userEvent.click(submit);
    expect(JSON.parse(JSON.stringify(generate.mock.lastCall?.[0])).vegan).toBe(true);
    await userEvent.click(checkbox);
    await userEvent.click(submit);
    expect(JSON.parse(JSON.stringify(generate.mock.lastCall?.[0]))).not.toHaveProperty("vegan");
  });

  it("clears the per-generation marker when loading a different saved child", async () => {
    vi.mocked(getNutritionMarkers).mockResolvedValue(["iron_deficiency"]);
    const generate = vi.fn();
    render(<ChildInputForm busy={false} onGenerate={generate} />);
    await userEvent.click(screen.getByRole("button", { name: /^Clinical/ }));
    await choose("Nutrition target marker", "iron deficiency");
    await userEvent.type(screen.getByLabelText("Case ID"), "CASE-1");
    await userEvent.click(await screen.findByRole("button", { name: "Load this record" }));
    await waitFor(() => expect(screen.getByLabelText("Name")).toHaveValue(storedProfile.display_name));
    expect(screen.getByRole("combobox", { name: "Nutrition target marker" })).toHaveTextContent("None - age-default ranking");
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate.mock.lastCall?.[0].clinical_marker).toBeUndefined();
  });

  it("blocks submission until failed nutrition-marker references are retried", async () => {
    vi.mocked(getNutritionMarkers).mockRejectedValueOnce(new Error("unavailable"));
    render(<ChildInputForm busy={false} onGenerate={vi.fn()} initialChild={{ display_name: "Test Child", date_of_birth: "2023-02-28" }} />);
    expect(await screen.findByRole("alert")).toHaveTextContent("Reference choices");
    expect(screen.getByRole("button", { name: "Generate both books" })).toBeDisabled();
    await userEvent.click(screen.getByRole("button", { name: "Retry reference choices" }));
    await waitFor(() => expect(screen.getByRole("button", { name: "Generate both books" })).toBeEnabled());
  });

  it("preserves an unsupported recorded language and states the renderer fallback", async () => {
    const generate = vi.fn();
    vi.mocked(getProfile).mockResolvedValue({ ...storedProfile, language_id: "Recorded language" });
    render(<ChildInputForm busy={false} onGenerate={generate} />);
    await userEvent.type(screen.getByLabelText("Case ID"), "CASE-1");
    await userEvent.click(await screen.findByRole("button", { name: "Load this record" }));
    await waitFor(() => expect(screen.getByRole("combobox", { name: "Language" })).toHaveTextContent("Recorded language"));
    expect(screen.getByText(/this value prints in English/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate.mock.lastCall?.[0].language_id).toBe("Recorded language");
  });

  it("blocks pending and invalid replacement uploads without retaining the old image", async () => {
    const readers = deferredReaders();
    const generate = vi.fn();
    render(<ChildInputForm busy={false} onGenerate={generate} initialChild={{ display_name: "Child", date_of_birth: "2022-01-01" }} />);
    await userEvent.click(screen.getByRole("button", { name: "Photographs" }));
    const file = screen.getByLabelText("Prescription", { exact: true });
    fireEvent.change(file, { target: { files: [new File(["synthetic"], "valid.png", { type: "image/png" })] } });
    expect(screen.getByRole("button", { name: "Generate both books" })).toBeDisabled();
    act(() => readers[0].onload?.());
    expect(screen.getByAltText("Prescription preview")).toBeInTheDocument();
    fireEvent.change(file, { target: { files: [new File(["synthetic"], "invalid.pdf", { type: "application/pdf" })] } });
    expect(screen.queryByAltText("Prescription preview")).not.toBeInTheDocument();
    expect(screen.getByRole("alert")).toHaveTextContent("cannot be printed");
    expect(screen.getByRole("button", { name: "Generate both books" })).toBeDisabled();
    expect(generate).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole("button", { name: "Remove prescription attachment" }));
    expect(screen.getByLabelText("Prescription", { exact: true })).toHaveValue("");
  });

  it("round-trips complete growth and repeated condition history without inferring values", async () => {
    const generate = vi.fn();
    const history = [
      { trigger_field: "Acute_Diarrhoea", flag_value: "Yes", class: "acute", onset_date: "2026-10-01", expires_after_days: 0, entered_by: "recorded clinician", specialist_target_id: "NT02" },
      { trigger_field: "Acute_Diarrhoea", flag_value: "Yes", class: "chronic", entered_by: "earlier record" },
    ];
    const growth = [{ measured_on: "2026-10-01", weight_kg: 12.375, weight_for_age_z: 0, bmi_for_age_z: -1.25, measured_by: "Recorded measurer", interpretation: "Exact recorded note" }];
    vi.mocked(getProfile).mockResolvedValue({ ...storedProfile, conditions: history, growth, preferences: [{ ingredient_id: "ING-EXACT", kind: "dislike", entered_by: "Recorded parent" }] });
    render(<ChildInputForm busy={false} onGenerate={generate} />);
    await userEvent.type(screen.getByLabelText("Case ID"), "CASE-1");
    await userEvent.click(await screen.findByRole("button", { name: "Load this record" }));
    await screen.findByText(/Loaded saved child/);
    expect(screen.getByText(/not accepted by inline book generation/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: /Clinical/ }));
    expect(screen.getByText(/expiry 0 days; specialist target NT02/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate.mock.lastCall?.[0]).toEqual(expect.objectContaining({ conditions: history, growth: [{
      measurement_position: null, edema: null,
      measured_on: "2026-10-01", measured_by: "Recorded measurer", interpretation: "Exact recorded note",
      exact_values: { weight_kg: "12.375", height_cm: null, head_circumference_cm: null, weight_for_age_z: "0", height_for_age_z: null, bmi_for_age_z: "-1.25" },
    }] }));
    expect(generate.mock.lastCall?.[0].preferences).toBeUndefined();
    await userEvent.click(screen.getByRole("button", { name: "Remove saved condition 1: Acute_Diarrhoea" }));
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate.mock.lastCall?.[0].conditions).toEqual([history[1]]);
    expect(generate.mock.lastCall?.[0].child_id).toBe(storedProfile.child_id);
  });

  it("preserves missing-reference declarations until explicitly removed", async () => {
    const generate = vi.fn();
    const known = { group: "Milk", status: "confirmed", source: "clinician_documented" };
    const legacy = { group: "LegacyGroup", status: "confirmed", source: "clinician_documented", severity: "systemic" };
    const suspected = { group: "LegacySuspected", status: "suspected", source: "parent_reported" };
    vi.mocked(getAllergens).mockResolvedValue([{ allergen_group: "Milk", corpus_tag: "Milk", screens: true, note: "" }]);
    vi.mocked(getProfile).mockResolvedValue({ ...storedProfile, allergens: [known, legacy, suspected] });
    render(<ChildInputForm busy={false} onGenerate={generate} />);
    await userEvent.type(screen.getByLabelText(/case id/i), "CASE-1");
    await userEvent.click(await screen.findByRole("button", { name: "Load this record" }));
    await screen.findByText("LegacyGroup (not in current reference)");
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate.mock.lastCall?.[0].allergens).toEqual([known, legacy, suspected]);
    await userEvent.click(screen.getByRole("button", { name: "Remove confirmed declaration LegacyGroup" }));
    await userEvent.click(screen.getByRole("button", { name: "Remove suspected declaration LegacySuspected" }));
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate.mock.lastCall?.[0].allergens).toEqual([known]);
  });

  it("surfaces a match banner for a typed case id and loads it into the form", async () => {
    render(<ChildInputForm busy={false} onGenerate={() => {}} />);

    // The lookup is debounced 500ms after the operator stops typing a case id, matching
    // internal/profile's FindMatches rule that a case id alone is enough to search on.
    await userEvent.type(screen.getByLabelText(/case id/i), "CASE-1");

    expect(await screen.findByText(/MG-C-00042/, {}, { timeout: 2000 }))
      .toBeInTheDocument();
    expect(screen.getByRole("button", { name: /load this record/i })).toBeInTheDocument();

    await userEvent.click(screen.getByRole("button", { name: /load this record/i }));

    await waitFor(() => expect(getProfile).toHaveBeenCalledWith("MG-C-00042"));
    // Loading the record prefills the form from the fetched profile, not from the match
    // candidate row -- the candidate is a summary, the profile is the source of truth.
    await waitFor(() =>
      expect(screen.getByLabelText(/^name$/i)).toHaveValue("Aarav Sen"));
  });

  it("never applies a match to the form until the operator explicitly loads it", async () => {
    render(<ChildInputForm busy={false} onGenerate={() => {}} />);

    const nameInput = screen.getByLabelText(/^name$/i);
    await userEvent.type(nameInput, "Aarav");
    await userEvent.type(screen.getByLabelText(/case id/i), "CASE-1");

    expect(await screen.findByText(/MG-C-00042/, {}, { timeout: 2000 }))
      .toBeInTheDocument();

    // A match being found is not itself a reason to touch any field -- only the operator's
    // explicit "Load this record" click may do that.
    expect(nameInput).toHaveValue("Aarav");

    await userEvent.click(screen.getByRole("button", { name: /load this record/i }));

    await waitFor(() => expect(nameInput).toHaveValue("Aarav Sen"));

    // loadMatch just rewrote caseId/name/dob/motherName to the loaded values -- exactly the
    // debounce effect's own dependency array. That must not re-trigger a fresh query that
    // finds the same record again and re-shows the banner the operator just dismissed by
    // loading it. Wait past the 500ms debounce window to give a regression a chance to fire.
    await new Promise((resolve) => setTimeout(resolve, 700));
    expect(screen.queryByRole("button", { name: /load this record/i })).not.toBeInTheDocument();
  });

  it("clears all attachment data, captions and file selections when another child is loaded", async () => {
    const generate = vi.fn();
    render(<ChildInputForm busy={false} onGenerate={generate} initialChild={{ display_name: "First child", date_of_birth: "2022-01-01" }} />);
    await userEvent.click(screen.getByRole("button", { name: "Photographs" }));
    for (const label of ["Front cover", "Back cover", "Prescription"]) {
      await userEvent.upload(screen.getByLabelText(label, { exact: true }), new File([label], "photo.png", { type: "image/png" }));
      await userEvent.type(screen.getByLabelText(`${label} caption (optional)`), `${label} for first child`);
      await screen.findByAltText(`${label} preview`);
    }
    await userEvent.type(screen.getByLabelText("Case ID"), "CASE-1");
    await userEvent.click(await screen.findByRole("button", { name: "Load this record" }, { timeout: 2000 }));
    await waitFor(() => expect(screen.getByLabelText("Name")).toHaveValue(storedProfile.display_name));
    for (const label of ["Front cover", "Back cover", "Prescription"]) {
      expect(screen.queryByAltText(`${label} preview`)).not.toBeInTheDocument();
      expect(screen.getByLabelText(`${label} caption (optional)`)).toHaveValue("");
      expect((screen.getByLabelText(label, { exact: true }) as HTMLInputElement).files).toHaveLength(0);
    }
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    const payload = generate.mock.calls[0][0];
    for (const key of ["photo_data_uri", "photo_caption", "parents_photo_data_uri", "parents_photo_caption", "prescription_photo_data_uri", "prescription_photo_caption"]) expect(payload[key]).toBeUndefined();
  });

  it("does not let delayed file reads restore an attachment after a child switch", async () => {
    const readers = deferredReaders();
    const generate = vi.fn();
    render(<ChildInputForm busy={false} onGenerate={generate} />);
    await userEvent.click(screen.getByRole("button", { name: "Photographs" }));
    for (const label of ["Front cover", "Back cover", "Prescription"]) {
      await userEvent.upload(screen.getByLabelText(label, { exact: true }), new File([label], "photo.png", { type: "image/png" }));
    }
    await userEvent.type(screen.getByLabelText("Case ID"), "CASE-1");
    await userEvent.click(await screen.findByRole("button", { name: "Load this record" }, { timeout: 2000 }));
    await waitFor(() => expect(screen.getByLabelText("Name")).toHaveValue(storedProfile.display_name));
    act(() => readers.forEach((reader) => reader.onload?.()));
    expect(screen.queryByRole("img")).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate.mock.calls[0][0].prescription_photo_data_uri).toBeUndefined();
    readers.forEach((reader) => expect(reader.abort).toHaveBeenCalled());
  });

  it("preserves uploads for the same known child and permits reselecting a removed file", async () => {
    render(<ChildInputForm busy={false} onGenerate={() => {}} />);
    await userEvent.type(screen.getByLabelText("Case ID"), "CASE-1");
    await userEvent.click(await screen.findByRole("button", { name: "Load this record" }, { timeout: 2000 }));
    await waitFor(() => expect(screen.getByLabelText("Name")).toHaveValue(storedProfile.display_name));
    await userEvent.click(screen.getByRole("button", { name: "Photographs" }));
    const file = new File(["same document"], "signed.png", { type: "image/png" });
    await userEvent.upload(screen.getByLabelText("Prescription", { exact: true }), file);
    await screen.findByAltText("Prescription preview");
    await userEvent.type(screen.getByLabelText("Prescription caption (optional)"), "Signed visit");
    await userEvent.type(screen.getByLabelText("Case ID"), " ");
    await userEvent.click(await screen.findByRole("button", { name: "Load this record" }, { timeout: 2000 }));
    await waitFor(() => expect(getProfile).toHaveBeenCalledTimes(2));
    expect(screen.getByAltText("Prescription preview")).toBeInTheDocument();
    expect(screen.getByLabelText("Prescription caption (optional)")).toHaveValue("Signed visit");
    await userEvent.click(screen.getByRole("button", { name: "Remove prescription attachment" }));
    expect(screen.getByLabelText("Prescription caption (optional)")).toHaveValue("");
    await userEvent.upload(screen.getByLabelText("Prescription", { exact: true }), file);
    expect(await screen.findByAltText("Prescription preview")).toBeInTheDocument();
  });

  it("treats returning to a saved child after explicitly starting a different child as a switch", async () => {
    const generate = vi.fn();
    render(<ChildInputForm busy={false} onGenerate={generate} />);
    await userEvent.type(screen.getByLabelText("Case ID"), "CASE-1");
    await userEvent.click(await screen.findByRole("button", { name: "Load this record" }, { timeout: 2000 }));
    await waitFor(() => expect(screen.getByLabelText("Name")).toHaveValue(storedProfile.display_name));
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "Different child" } });
    await userEvent.click(await screen.findByRole("button", { name: "This is a different child" }, { timeout: 2000 }));
    await userEvent.click(screen.getByRole("button", { name: "Photographs" }));
    await userEvent.upload(screen.getByLabelText("Prescription", { exact: true }), new File(["different child"], "signed.png", { type: "image/png" }));
    await screen.findByAltText("Prescription preview");
    await userEvent.type(screen.getByLabelText("Case ID"), " ");
    await userEvent.click(await screen.findByRole("button", { name: "Load this record" }, { timeout: 2000 }));
    await waitFor(() => expect(screen.getByLabelText("Name")).toHaveValue(storedProfile.display_name));
    expect(screen.queryByAltText("Prescription preview")).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate.mock.calls[0][0].prescription_photo_data_uri).toBeUndefined();
  });

  it("keeps the latest requested child when profile responses arrive out of order", async () => {
    const first = deferred<StoredProfile>();
    const second = deferred<StoredProfile>();
    vi.mocked(matchProfiles).mockResolvedValue([candidate, { ...candidate, child_id: "C-2", display_name: "Second child" }]);
    vi.mocked(getProfile).mockImplementation((id) => id === candidate.child_id ? first.promise : second.promise);
    render(<ChildInputForm busy={false} onGenerate={() => {}} />);
    await userEvent.type(screen.getByLabelText("Case ID"), "CASE-1");
    await waitFor(() => expect(screen.getAllByRole("button", { name: "Load this record" })).toHaveLength(2));
    await userEvent.click(screen.getAllByRole("button", { name: "Load this record" })[0]);
    await userEvent.click(screen.getAllByRole("button", { name: "Load this record" })[1]);
    await act(async () => second.resolve({ ...storedProfile, child_id: "C-2", display_name: "Second child" }));
    await act(async () => first.resolve(storedProfile));
    expect(screen.getByLabelText("Name")).toHaveValue("Second child");
  });

  it("does not overwrite identity edits made while a saved child is loading", async () => {
    const pending = deferred<StoredProfile>();
    vi.mocked(getProfile).mockReturnValue(pending.promise);
    render(<ChildInputForm busy={false} onGenerate={() => {}} />);
    await userEvent.type(screen.getByLabelText("Case ID"), "CASE-1");
    await userEvent.click(await screen.findByRole("button", { name: "Load this record" }, { timeout: 2000 }));
    await userEvent.type(screen.getByLabelText("Name"), "New identity");
    await act(async () => pending.resolve(storedProfile));
    expect(screen.getByLabelText("Name")).toHaveValue("New identity");
    expect(screen.getByRole("alert")).toHaveTextContent("form changed");
  });

  it("retains saved allergen provenance and resolved history in the generated request", async () => {
    const allergens = [
      { group: "Milk", status: "confirmed", source: "clinician_documented", severity: "systemic", last_reaction_on: "2026-01-02", entered_by: "DR-2" },
      { group: "Peanut", status: "resolved", source: "parent_reported" },
    ];
    vi.mocked(getProfile).mockResolvedValue({ ...storedProfile, allergens });
    const generate = vi.fn();
    render(<ChildInputForm busy={false} onGenerate={generate} />);
    await userEvent.type(screen.getByLabelText("Case ID"), "CASE-1");
    await userEvent.click(await screen.findByRole("button", { name: "Load this record" }, { timeout: 2000 }));
    await waitFor(() => expect(screen.getByLabelText("Name")).toHaveValue(storedProfile.display_name));
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate.mock.calls[0][0].allergens).toEqual(allergens);
    expect(screen.getByText(/This server did not return growth or condition history/)).toBeInTheDocument();
  });

  it("deduplicates confirmed and suspected declarations and exposes unscreened groups", async () => {
    vi.mocked(getAllergens).mockResolvedValue([{ allergen_group: "Tree nuts", screens: false, provider_recipe_matches: 0, corpus_tag: null, note: "No provider recipe association" }]);
    const generate = vi.fn();
    render(<ChildInputForm busy={false} onGenerate={generate} initialChild={{ display_name: "Child", date_of_birth: "2022-01-01" }} />);
    const suspected = within(await screen.findByRole("group", { name: "Suspected allergens" })).getByRole("button");
    await userEvent.click(suspected);
    const confirmed = within(screen.getByRole("group", { name: /Confirmed allergens/ })).getByRole("button");
    await userEvent.click(confirmed);
    expect(confirmed).toHaveAttribute("aria-pressed", "true");
    expect(suspected).toBeDisabled();
    expect(confirmed).toHaveTextContent("provider recipe gap");
    await choose("Tree nuts source (required)", "Parent reported");
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate.mock.calls[0][0].allergens).toEqual([{ group: "Tree nuts", status: "confirmed", source: "parent_reported" }]);
  });

  it.each(["confirmed", "suspected"])("requires an explicit source for a new %s declaration and keeps unknown severity unset", async (status) => {
    vi.mocked(getAllergens).mockResolvedValue([{ allergen_group: "Milk", screens: true, corpus_tag: "Milk", note: "" }]);
    const generate = vi.fn();
    render(<ChildInputForm busy={false} onGenerate={generate} initialChild={{ display_name: "Child", date_of_birth: "2022-01-01" }} />);
    await userEvent.click(within(await screen.findByRole("group", { name: status === "confirmed" ? /Confirmed allergens/ : "Suspected allergens" })).getByRole("button"));
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate).not.toHaveBeenCalled();
    expect(screen.getByRole("alert")).toHaveTextContent("none has been assumed");
    await choose("Milk source (required)", "Clinician documented");
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate.mock.lastCall?.[0].allergens).toEqual([{ group: "Milk", status, source: "clinician_documented" }]);
    await choose("Milk recorded severity", "mild");
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate.mock.lastCall?.[0].allergens[0].severity).toBe("mild");
    await choose("Milk recorded severity", "Not recorded");
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate.mock.lastCall?.[0].allergens[0].severity).toBeUndefined();
  });

  it("clears declaration metadata and validation when replacing the child", async () => {
    vi.mocked(getAllergens).mockResolvedValue([{ allergen_group: "Milk", screens: true, corpus_tag: "Milk", note: "" }]);
    const generate = vi.fn();
    render(<ChildInputForm busy={false} onGenerate={generate} initialChild={{ display_name: "Previous child", date_of_birth: "2022-01-01" }} />);
    await userEvent.click(within(await screen.findByRole("group", { name: /Confirmed allergens/ })).getByRole("button"));
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(screen.getByRole("alert")).toHaveTextContent("recorded source");
    await choose("Milk source (required)", "Clinician documented");
    await choose("Milk recorded severity", "systemic");
    await userEvent.type(screen.getByLabelText("Case ID"), "CASE-1");
    await userEvent.click(await screen.findByRole("button", { name: "Load this record" }));
    await waitFor(() => expect(screen.getByLabelText("Name")).toHaveValue(storedProfile.display_name));
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(screen.queryByRole("combobox", { name: "Milk source (required)" })).not.toBeInTheDocument();
    await userEvent.click(within(screen.getByRole("group", { name: /Confirmed allergens/ })).getByRole("button"));
    expect(screen.getByRole("combobox", { name: "Milk source (required)" })).toHaveTextContent("Choose the recorded source");
    expect(screen.getByRole("combobox", { name: "Milk recorded severity" })).toHaveTextContent("Not recorded");
  });

  it("preserves reaction date and attribution across explicit allergen status changes", async () => {
    const recorded = { group: "Milk", status: "confirmed", source: "clinician_documented", severity: "systemic", last_reaction_on: "2026-01-02", entered_by: "DR-2" };
    vi.mocked(getProfile).mockResolvedValue({ ...storedProfile, allergens: [recorded] });
    const generate = vi.fn();
    render(<ChildInputForm busy={false} onGenerate={generate} />);
    await userEvent.type(screen.getByLabelText("Case ID"), "CASE-1");
    await userEvent.click(await screen.findByRole("button", { name: "Load this record" }));
    await screen.findByText(/Last reaction: 2026-01-02. Entered by: DR-2/);
    for (const status of ["suspected", "resolved", "confirmed"]) {
      await choose("Milk status", status);
      await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
      expect(generate.mock.lastCall?.[0].allergens).toEqual([{ ...recorded, status }]);
    }
    await choose("Milk status", "Remove from this request");
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate.mock.lastCall?.[0].allergens).toEqual([]);
  });

  it("blocks incomplete or invalid growth rows without rounding exact measurements", async () => {
    const generate = vi.fn();
    render(<ChildInputForm busy={false} onGenerate={generate} initialChild={{ display_name: "Child", date_of_birth: "2022-01-01" }} />);
    await userEvent.click(screen.getByRole("button", { name: "Growth measurements" }));
    await userEvent.click(screen.getByRole("button", { name: "Add a visit" }));
    fireEvent.change(screen.getByLabelText("Weight (kg) (visit 1)"), { target: { value: "12.375" } });
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate).not.toHaveBeenCalled();
    expect(screen.getByRole("alert")).toHaveTextContent("measurement date");
    fireEvent.change(screen.getByLabelText("Measurement date (visit 1)"), { target: { value: "2026-01-02" } });
    fireEvent.change(screen.getByLabelText("Weight-for-age z-score (visit 1)"), { target: { value: "invalid" } });
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate).not.toHaveBeenCalled();
    fireEvent.change(screen.getByLabelText("Weight-for-age z-score (visit 1)"), { target: { value: "-1.25" } });
    fireEvent.change(screen.getByLabelText("BMI-for-age z-score (visit 1)"), { target: { value: "0" } });
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate.mock.calls[0][0].growth).toEqual([expect.objectContaining({ exact_values: { weight_kg: "12.375", weight_for_age_z: "-1.25", bmi_for_age_z: "0", height_cm: null, height_for_age_z: null, head_circumference_cm: null } })]);
  });

  it("preserves exact saved decimal strings through unrelated and intentional measurement edits", async () => {
    const generate = vi.fn();
    const exact = { weight_kg: "12.375000000000000001", height_cm: "96.543210987654321", head_circumference_cm: null, weight_for_age_z: "0", height_for_age_z: null, bmi_for_age_z: "-1.234567890123456789" };
    vi.mocked(getProfile).mockResolvedValue({ ...storedProfile, growth_revision: "revision", growth: [{ measured_on: "2026-10-01", weight_kg: 12.375, height_cm: 96.54321098765432, head_circumference_cm: 0, exact_values: exact, measured_by: "Recorded measurer" }] });
    render(<ChildInputForm busy={false} onGenerate={generate} />);
    await userEvent.type(screen.getByLabelText("Case ID"), "CASE-1");
    await userEvent.click(await screen.findByRole("button", { name: "Load this record" }));
    await screen.findByText(/Loaded saved child/);
    await userEvent.click(screen.getByRole("button", { name: /^Growth measurements/ }));
    expect(screen.getByLabelText("Weight (kg) (visit 1)")).toHaveValue(exact.weight_kg);
    expect(screen.getByLabelText("Head circumference (cm) (visit 1)")).toHaveValue("");
    expect(screen.getByText(/summary height prints whole centimetres/)).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("Clinician note (visit 1)"), { target: { value: "Unrelated note edit" } });
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate.mock.lastCall?.[0].growth).toEqual([{ measurement_position: null, edema: null, measured_on: "2026-10-01", measured_by: "Recorded measurer", interpretation: "Unrelated note edit", exact_values: exact }]);
    fireEvent.change(screen.getByLabelText("Height (cm) (visit 1)"), { target: { value: "97.1234567890123456789" } });
    fireEvent.change(screen.getByLabelText("BMI-for-age z-score (visit 1)"), { target: { value: "" } });
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    const payload = JSON.parse(JSON.stringify(generate.mock.lastCall?.[0]));
    expect(payload.growth[0].exact_values).toEqual({ ...exact, height_cm: "97.1234567890123456789", bmi_for_age_z: null });
    expect(payload.growth[0]).not.toHaveProperty("height_cm");
    expect(payload).not.toHaveProperty("growth_revision");
  });

  it("rejects display overflow and nonzero underflow while normalizing decimal syntax without rounding", async () => {
    const generate = vi.fn();
    render(<ChildInputForm busy={false} onGenerate={generate} initialChild={{ display_name: "Child", date_of_birth: "2022-01-01" }} />);
    await userEvent.click(screen.getByRole("button", { name: "Growth measurements" }));
    await userEvent.click(screen.getByRole("button", { name: "Add a visit" }));
    fireEvent.change(screen.getByLabelText("Measurement date (visit 1)"), { target: { value: "2026-01-02" } });
    for (const value of ["1e999", "1e-999", "NaN", "Infinity"]) {
      fireEvent.change(screen.getByLabelText("Weight (kg) (visit 1)"), { target: { value } });
      await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
      expect(generate).not.toHaveBeenCalled();
      expect(screen.getByRole("alert")).toHaveTextContent("book display range");
    }
    fireEvent.change(screen.getByLabelText("Weight (kg) (visit 1)"), { target: { value: "+0012.375000000000000001" } });
    fireEvent.change(screen.getByLabelText("BMI-for-age z-score (visit 1)"), { target: { value: "-.1234567890123456789" } });
    fireEvent.change(screen.getByLabelText("Height (cm) (visit 1)"), { target: { value: "96." } });
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate.mock.lastCall?.[0].growth[0].exact_values).toEqual({ weight_kg: "12.375000000000000001", height_cm: "96", bmi_for_age_z: "-0.1234567890123456789", head_circumference_cm: null, weight_for_age_z: null, height_for_age_z: null });
    for (const [value, expected] of [["+.5", "0.5"], ["-.5", "-0.5"], ["000.5", "0.5"], ["1.e+02", "1e+02"], ["0e-999", "0e-999"]]) {
      fireEvent.change(screen.getByLabelText("Weight (kg) (visit 1)"), { target: { value } });
      await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
      expect(generate.mock.lastCall?.[0].growth[0].exact_values.weight_kg).toBe(expected);
    }
  });

  it("requires reference recovery and omits a dropdown value after it is cleared", async () => {
    vi.mocked(getAllergens).mockRejectedValueOnce(new Error("offline"));
    vi.mocked(getEnums).mockResolvedValue({ diet_type: [{ value: "Vegetarian", count: 10 }] });
    const generate = vi.fn();
    render(<ChildInputForm busy={false} onGenerate={generate} initialChild={{ display_name: "Child", date_of_birth: "2022-01-01" }} />);
    expect(await screen.findByRole("alert")).toHaveTextContent("Reference choices");
    expect(screen.getByRole("button", { name: "Generate both books" })).toBeDisabled();
    await userEvent.click(screen.getByRole("button", { name: "Retry reference choices" }));
    await waitFor(() => expect(screen.getByRole("button", { name: "Generate both books" })).toBeEnabled());
    await choose("Diet", "Vegetarian (10 recipes)");
    await choose("Diet", "No preference");
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate.mock.calls[0][0].diet_type).toBeUndefined();
  });

  it("does not infer a chronic lifetime and sends explicitly recorded acute timing", async () => {
    vi.mocked(getClinicalMarkers).mockResolvedValue([{ trigger_field: "Fever_Flag", rule_ids: "R-1", domains: "Illness", engine_actions: "record", specialist_required: "", trigger_operator: "equals", values: [{ value: "Y", rule_id: "R-1", loadable: true }] }]);
    const generate = vi.fn();
    render(<ChildInputForm busy={false} onGenerate={generate} initialChild={{ display_name: "Child", date_of_birth: "2022-01-01" }} />);
    await userEvent.click(screen.getByRole("button", { name: "Clinical" }));
    await userEvent.click(await screen.findByRole("button", { name: "Fever_Flag" }));
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate.mock.calls[0][0].conditions[0].class).toBeUndefined();
    await choose("Fever_Flag classification", "acute");
    fireEvent.change(screen.getByLabelText("Fever_Flag onset date (if recorded)"), { target: { value: "2026-01-02" } });
    fireEvent.change(screen.getByLabelText("Fever_Flag recorded expiry window (days)"), { target: { value: "5" } });
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate.mock.calls[1][0].conditions).toEqual([{ trigger_field: "Fever_Flag", flag_value: "Y", class: "acute", onset_date: "2026-01-02", expires_after_days: 5 }]);
  });

  it("rejects future birth dates and aggregate encoded uploads over the request cap", async () => {
    const generate = vi.fn();
    const readers = deferredReaders();
    render(<ChildInputForm busy={false} onGenerate={generate} initialChild={{ display_name: "Child", date_of_birth: "2999-01-01" }} />);
    await waitFor(() => expect(screen.getByRole("button", { name: "Generate both books" })).toBeEnabled());
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(screen.getByRole("alert")).toHaveTextContent("future");
    fireEvent.change(screen.getByLabelText(/Date of birth/), { target: { value: "2022-01-01" } });
    await userEvent.click(screen.getByRole("button", { name: "Photographs" }));
    for (const label of ["Front cover", "Back cover"]) await userEvent.upload(screen.getByLabelText(label, { exact: true }), new File([label], "photo.png", { type: "image/png" }));
    act(() => readers.forEach((reader) => { reader.result = `data:image/png;base64,${"A".repeat(9 * 1024 * 1024)}`; reader.onload?.(); }));
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate).not.toHaveBeenCalled();
    expect(screen.getByRole("alert")).toHaveTextContent("combined request exceeds 16 MB");
  });
});
