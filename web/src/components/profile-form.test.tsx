import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it, vi, beforeEach } from "vitest";
import { ProfileForm } from "./profile-form";
import { getProfileEngineInput, getAllergens, getNutritionMarkers } from "@/lib/api";
import userEvent from "@testing-library/user-event";

// ProfileForm loads reference vocabularies on mount. Mocking the whole api module
// keeps the test off the network; the empty arrays are the honest shape for "the
// vocabularies loaded and contained nothing", which is what an unseeded database returns.
vi.mock("@/lib/api", () => ({
  getAllergens: vi.fn(() => Promise.resolve([])),
  getClinicalMarkers: vi.fn(() => Promise.resolve([])),
  getNutritionMarkers: vi.fn(() => Promise.resolve([])),
  getEnums: vi.fn(() => Promise.resolve({})),
  getRegions: vi.fn(() => Promise.resolve([])),
  getCuisines: vi.fn(() => Promise.resolve([])),
  getSpecialCareConditions: vi.fn(() => Promise.resolve([])),
  getProfileEngineInput: vi.fn(),
}));

describe("ProfileForm", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(getAllergens).mockResolvedValue([]);
    vi.mocked(getNutritionMarkers).mockResolvedValue([]);
    HTMLElement.prototype.scrollIntoView = vi.fn();
  });


  it("reports documented Mustard matching without implying complete coverage", async () => {
    const legacyNote = "89 provider recipes; 2 overrides. Limited matching; 317 unknown ingredient rows remain.";
    vi.mocked(getAllergens).mockResolvedValue([
      { allergen_group: "Mustard", corpus_tag: null, screens: true, provider_recipe_matches: 89, note: legacyNote },
      { allergen_group: "Milk", corpus_tag: "Milk", screens: true, provider_recipe_matches: 1, note: "limited exact matches" },
    ]);
    render(<ProfileForm onSubmit={() => {}} loading={false} />);
    const declared = within(screen.getByRole("group", { name: "Declared allergens" }));
    const mustard = await declared.findByRole("button", { name: "Mustard - limited matching evidence" });
    expect(mustard).toHaveAttribute("title", expect.stringContaining("89 provider recipes"));
    expect(mustard).toHaveAttribute("title", legacyNote);
    expect(within(mustard).getByText("Mustard - limited matching evidence")).not.toHaveClass("border-dashed");
    expect(declared.getByRole("button", { name: "Milk - limited matching evidence" })).toHaveAttribute("title", "limited exact matches");
    expect(declared.getByText(/incomplete tagging/)).toBeInTheDocument();
    expect(screen.queryByText(/no tag anywhere|every result is labelled unscreened/)).not.toBeInTheDocument();
  });

  it("submits canonical confirmed and suspected values despite coverage labels", async () => {
    vi.mocked(getAllergens).mockResolvedValue([
      { allergen_group: "Mustard", corpus_tag: null, screens: true, provider_recipe_matches: 89, note: "limited matching" },
      { allergen_group: "Milk", corpus_tag: "Milk", screens: true, provider_recipe_matches: 1, note: "limited exact matches" },
    ]);
    const onSubmit = vi.fn();
    render(<ProfileForm onSubmit={onSubmit} loading={false} />);
    const declared = within(screen.getByRole("group", { name: "Declared allergens" }));
    const suspected = within(screen.getByRole("group", { name: "Suspected allergens" }));
    fireEvent.click(await declared.findByRole("button", { name: "Mustard - limited matching evidence" }));
    expect(suspected.getByRole("button", { name: "Mustard - limited matching evidence" })).toBeDisabled();
    fireEvent.click(suspected.getByRole("button", { name: "Milk - limited matching evidence" }));
    fireEvent.change(screen.getByLabelText(/age \(months\)/i), { target: { value: "9" } });
    fireEvent.click(screen.getByRole("button", { name: /search/i }));
    await waitFor(() => expect(onSubmit).toHaveBeenCalledWith(expect.objectContaining({
      age_months: 9, allergens: ["Mustard"], suspected_allergens: ["Milk"],
    })));
  });

  it("offers the engine nutrition marker vocabulary instead of an independent list", async () => {
    vi.mocked(getNutritionMarkers).mockResolvedValue(["iron_deficiency"]);
    const submit = vi.fn();
    render(<ProfileForm onSubmit={submit} loading={false} />);
    fireEvent.change(screen.getByLabelText(/Age \(months\)/), { target: { value: "36" } });
    await userEvent.click(screen.getByRole("button", { name: /^Clinical/ }));
    screen.getByRole("combobox", { name: "Nutrition target marker" }).focus();
    await userEvent.keyboard("{ArrowDown}");
    expect(screen.getAllByRole("option").map((option) => option.textContent)).toEqual(["None - age-default ranking", "iron deficiency"]);
    await userEvent.click(screen.getByRole("option", { name: "iron deficiency" }));
    await userEvent.click(screen.getByRole("button", { name: "Search" }));
    expect(submit.mock.lastCall?.[0].clinical_marker).toBe("iron_deficiency");
  });

  it("shows the age field without any interaction", async () => {
    // Age is engine step 1, a hard filter and the only required field. It must never
    // sit behind a disclosure control.
    render(<ProfileForm onSubmit={() => {}} loading={false} />);
    await waitFor(() => expect(screen.getByLabelText(/age \(months\)/i)).toBeInTheDocument());
  });

  it("shows the declared allergens fieldset without any interaction", async () => {
    // Allergens are engine step 2, the other hard filter. Same rule as age.
    render(<ProfileForm onSubmit={() => {}} loading={false} />);
    // Matched on the legend element specifically: "Declared allergens" also appears in
    // the suspected-allergen fieldset's prose, which points back at this control.
    await waitFor(() => expect(
      screen.getByText(/declared allergens/i, { selector: "legend" }),
    ).toBeInTheDocument());
  });

  it("disables submit until an age is entered", async () => {
    render(<ProfileForm onSubmit={() => {}} loading={false} />);
    const submit = await screen.findByRole("button", { name: /search/i });
    expect(submit).toBeDisabled();
  });

  it("submits the entered age", async () => {
    const onSubmit = vi.fn();
    render(<ProfileForm onSubmit={onSubmit} loading={false} />);
    const age = await screen.findByLabelText(/age \(months\)/i);
    fireEvent.change(age, { target: { value: "8" } });
    fireEvent.click(screen.getByRole("button", { name: /search/i }));
    await waitFor(() => expect(onSubmit).toHaveBeenCalledWith(
      expect.objectContaining({ age_months: 8 }),
    ));
  });

  it("sends no undefined optional fields when only age is set", async () => {
    // The engine treats a present-but-empty filter differently from an absent one.
    // Nothing the operator did not fill in may reach the request as a value.
    const onSubmit = vi.fn();
    render(<ProfileForm onSubmit={onSubmit} loading={false} />);
    const age = await screen.findByLabelText(/age \(months\)/i);
    fireEvent.change(age, { target: { value: "8" } });
    fireEvent.click(screen.getByRole("button", { name: /search/i }));
    await waitFor(() => expect(onSubmit).toHaveBeenCalled());
    const payload = onSubmit.mock.calls[0][0];
    expect(payload.diet_type).toBeUndefined();
    expect(payload.allergens).toBeUndefined();
    expect(payload.region_culture).toBeUndefined();
    expect(payload.meal_type).toBeUndefined();
  });

  it("shows the running state while a search is in flight", async () => {
    render(<ProfileForm onSubmit={() => {}} loading={true} />);
    expect(await screen.findByRole("button", { name: /running engine/i })).toBeDisabled();
  });

  it("keeps logistics controls collapsed until opened", async () => {
    // Meal type, budget and timing are rankers, not safety filters. They start closed so
    // the operator reaches Search without scrolling past controls a routine query ignores.
    render(<ProfileForm onSubmit={() => {}} loading={false} />);
    const trigger = await screen.findByRole("button", { name: /logistics/i });
    expect(trigger).toHaveAttribute("aria-expanded", "false");
    fireEvent.click(trigger);
    await waitFor(() => expect(trigger).toHaveAttribute("aria-expanded", "true"));
  });

  it("keeps clinical controls collapsed until opened", async () => {
    render(<ProfileForm onSubmit={() => {}} loading={false} />);
    const trigger = await screen.findByRole("button", { name: /clinical/i });
    expect(trigger).toHaveAttribute("aria-expanded", "false");
  });

  it("leaves the two hard-filter sections expanded on first render", async () => {
    // Age and allergens are engine steps 1 and 2. A collapsed safety control is a
    // regression, not a layout preference.
    render(<ProfileForm onSubmit={() => {}} loading={false} />);
    const basics = await screen.findByRole("button", { name: /basics/i });
    const allergens = await screen.findByRole("button", { name: /^allergens/i });
    expect(basics).toHaveAttribute("aria-expanded", "true");
    expect(allergens).toHaveAttribute("aria-expanded", "true");
  });

  it("offers every positive month in the existing range and every result limit without rounding", async () => {
    const submit = vi.fn();
    render(<ProfileForm onSubmit={submit} loading={false} />);
    const age = await screen.findByRole("combobox", { name: /Age \(months\)/ });
    expect(Array.from((age as HTMLSelectElement).options).map((option) => option.value))
      .toEqual(["", ...Array.from({ length: 216 }, (_, index) => String(index + 1))]);
    fireEvent.change(age, { target: { value: "155" } });
    fireEvent.click(screen.getByRole("button", { name: /Logistics/ }));
    const limit = screen.getByRole("combobox", { name: "Result limit" });
    expect((limit as HTMLSelectElement).options).toHaveLength(201);
    fireEvent.change(limit, { target: { value: "137" } });
    await waitFor(() => expect(screen.getByRole("button", { name: "Search" })).toBeEnabled());
    fireEvent.click(screen.getByRole("button", { name: "Search" }));
    expect(submit).toHaveBeenCalledWith(expect.objectContaining({ age_months: 155, limit: 137 }));
  });

  it("preserves loaded values outside current choices and names every selectable field", async () => {
    vi.mocked(getProfileEngineInput).mockResolvedValue({
      profile: { age_months: 240, max_prep_time_min: 17 }, as_of: "2026-11-18", dropped: [],
    });
    const submit = vi.fn();
    render(<ProfileForm onSubmit={submit} loading={false} />);
    fireEvent.click(screen.getByRole("button", { name: "Load stored profile" }));
    fireEvent.change(screen.getByLabelText("Child id"), { target: { value: "C-1" } });
    fireEvent.click(screen.getByRole("button", { name: "Load" }));
    await waitFor(() => expect(screen.getByLabelText(/Age \(months\)/)).toHaveValue("240"));
    for (const section of ["Clinical", "Culture & region", "Logistics"]) fireEvent.click(screen.getByRole("button", { name: new RegExp(`^${section}`) }));
    for (const name of ["Diet type", "Nutrition target marker", "Special-care condition", "Region", "Cuisine cluster", "Meal type", "Budget band", "Max prep (min)", "Max cook (min)"]) {
      expect(screen.getByRole("combobox", { name })).toBeInTheDocument();
    }
    expect(screen.getByRole("combobox", { name: "Max prep (min)" })).toHaveTextContent("17 (loaded value)");
    fireEvent.click(screen.getByRole("button", { name: "Search" }));
    expect(submit).toHaveBeenCalledWith(expect.objectContaining({ age_months: 240, max_prep_time_min: 17 }));
  });

  it("requires reference recovery before submitting", async () => {
    vi.mocked(getAllergens).mockRejectedValueOnce(new Error("offline"));
    render(<ProfileForm onSubmit={() => {}} loading={false} />);
    fireEvent.change(screen.getByLabelText(/Age \(months\)/), { target: { value: "36" } });
    expect(await screen.findByRole("alert")).toHaveTextContent("Reference choices");
    expect(screen.getByRole("button", { name: "Search" })).toBeDisabled();
    fireEvent.click(screen.getByRole("button", { name: "Retry reference choices" }));
    await waitFor(() => expect(screen.getByRole("button", { name: "Search" })).toBeEnabled());
  });

  it("prevents reset while a stored record is loading", async () => {
    let resolveLoad!: (value: Awaited<ReturnType<typeof getProfileEngineInput>>) => void;
    vi.mocked(getProfileEngineInput).mockReturnValueOnce(new Promise((resolve) => { resolveLoad = resolve; }));
    render(<ProfileForm onSubmit={() => {}} loading={false} />);
    await userEvent.click(screen.getByRole("button", { name: "Load stored profile" }));
    fireEvent.change(screen.getByLabelText("Child id"), { target: { value: "SYN-PENDING" } });
    await userEvent.click(screen.getByRole("button", { name: "Load" }));
    const reset = screen.getByRole("button", { name: "New search profile" });
    expect(reset).toBeDisabled();
    await userEvent.click(reset);
    await act(async () => { resolveLoad({profile:{child_id:"SYN-PENDING",age_months:36},as_of:"2026-11-24",dropped:[]}); });
    expect(await screen.findByText(/Linked record: SYN-PENDING/)).toBeInTheDocument();
    await userEvent.click(reset);
    expect(screen.queryByText(/Linked record:/)).not.toBeInTheDocument();
    expect(screen.getByLabelText(/Age \(months\)/)).toHaveValue("");
  });

  it("retains the successfully loaded record through edits and a failed different load", async () => {
    vi.mocked(getProfileEngineInput).mockResolvedValueOnce({
      profile: { child_id: "SYN-LOADED", age_months: 36 }, as_of: "2026-11-24", dropped: ["Expired acute concern retained in history"],
    }).mockRejectedValueOnce(new Error("Record not found"));
    const submit = vi.fn();
    render(<ProfileForm onSubmit={submit} loading={false} />);
    fireEvent.click(screen.getByRole("button", { name: "Load stored profile" }));
    fireEvent.change(screen.getByLabelText("Child id"), { target: { value: "SYN-LOADED" } });
    fireEvent.click(screen.getByRole("button", { name: "Load" }));
    await screen.findByText(/Linked record: SYN-LOADED/);
    fireEvent.change(screen.getByLabelText(/Age \(months\)/), { target: { value: "37" } });
    fireEvent.change(screen.getByLabelText("Child id"), { target: { value: "SYN-NOT-LOADED" } });
    fireEvent.click(screen.getByRole("button", { name: "Search" }));
    expect(submit.mock.lastCall?.[0]).toMatchObject({ child_id: "SYN-LOADED", age_months: 37 });
    fireEvent.click(screen.getByRole("button", { name: "Load" }));
    await screen.findByText("Record not found");
    fireEvent.click(screen.getByRole("button", { name: "Search" }));
    expect(submit.mock.lastCall?.[0].child_id).toBe("SYN-LOADED");
    expect(screen.getByText("Expired acute concern retained in history")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "New search profile" }));
    expect(screen.queryByText(/Linked record:/)).not.toBeInTheDocument();
    expect(screen.getByLabelText(/Age \(months\)/)).toHaveValue("");
    fireEvent.change(screen.getByLabelText(/Age \(months\)/), { target: { value: "36" } });
    fireEvent.click(screen.getByRole("button", { name: "Search" }));
    expect(submit.mock.lastCall?.[0].child_id).toBeUndefined();
  });
});
