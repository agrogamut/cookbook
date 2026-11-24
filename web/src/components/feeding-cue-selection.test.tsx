import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { ChildInputForm } from "./child-input-form";
import { getProfile, matchProfiles } from "@/lib/api";

const field = "Force_Feeding_or_Cue_Issue";
vi.mock("@/lib/api", () => ({
  getRegions: vi.fn(async () => []), getCuisines: vi.fn(async () => []),
  getAllergens: vi.fn(async () => []), getEnums: vi.fn(async () => ({})),
  getSpecialCareConditions: vi.fn(async () => []), getNutritionMarkers: vi.fn(async () => []),
  getClinicalMarkers: vi.fn(async () => [{ trigger_field: "Force_Feeding_or_Cue_Issue", rule_ids: "CR-FEED-001", domains: "Feeding Behaviour", engine_actions: "ADVISE", specialist_required: "Feeding specialist if severe", trigger_operator: "equals", values: [{ value: "Present", rule_id: "CR-FEED-001", loadable: true }] }]),
  matchProfiles: vi.fn(async () => []), getProfile: vi.fn(),
}));

describe("feeding-cue selection", () => {
  beforeEach(() => vi.mocked(matchProfiles).mockResolvedValue([]));

  it("submits the source value only when selected, without inferred timing", async () => {
    const generate = vi.fn();
    render(<ChildInputForm busy={false} onGenerate={generate} initialChild={{ display_name: "Selection test", date_of_birth: "2023-01-01" }} />);
    await userEvent.click(screen.getByRole("button", { name: /^Clinical/ }));
    const toggle = await screen.findByRole("button", { name: field });
    expect(toggle).toHaveAttribute("aria-pressed", "false");
    expect(screen.getByText(/Present includes fixed feeding-cue guidance/)).toBeInTheDocument();
    await userEvent.click(toggle);
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate.mock.lastCall?.[0].conditions).toEqual([{ trigger_field: field, flag_value: "Present" }]);
    await userEvent.click(toggle);
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate.mock.lastCall?.[0].conditions ?? []).toEqual([]);
  });

  it("retains a saved selection exactly until the operator removes it", async () => {
    const recorded = { trigger_field: field, flag_value: "Present", class: "acute" as const, onset_date: "2026-11-01", expires_after_days: 2, entered_by: "Recorded operator" };
    vi.mocked(getProfile).mockResolvedValue({ child_id: "C-CUES", date_of_birth: "2023-01-01", display_name: "Selection test", sex: "male", allergens: [], conditions: [recorded], growth: [] });
    const generate = vi.fn();
    vi.mocked(matchProfiles).mockResolvedValue([{ child_id: "C-CUES", case_id: "CUES", display_name: "Selection test", date_of_birth: "2023-01-01", last_touched: "2026-11-24T00:00:00Z" }]);
    render(<ChildInputForm busy={false} onGenerate={generate} />);
    await userEvent.type(screen.getByLabelText("Case ID"), "CUES");
    await userEvent.click(await screen.findByRole("button", { name: "Load this record" }));
    await waitFor(() => expect(screen.getByLabelText("Name")).toHaveValue("Selection test"));
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate.mock.lastCall?.[0].conditions).toEqual([recorded]);
    await userEvent.click(screen.getByRole("button", { name: /^Clinical/ }));
    await userEvent.click(screen.getByRole("button", { name: `Remove saved condition 1: ${field}` }));
    await userEvent.click(screen.getByRole("button", { name: "Generate both books" }));
    expect(generate.mock.lastCall?.[0].conditions ?? []).toEqual([]);
  });
});
