import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";
import { ClinicalFlagsFieldset } from "./clinical-flags-fieldset";
import type { ClinicalMarker } from "@/lib/types";

it("shows and explicitly clears omitted, inert and unsupported loaded flags without coercing them", () => {
  const onClear = vi.fn();
  const onSet = vi.fn();
  const markers: ClinicalMarker[] = [
    { trigger_field: "Inert", trigger_operator: "less_than", domains: "Clinical", specialist_required: "", rule_ids: "R1", engine_actions: "", values: [] },
    { trigger_field: "Changed", trigger_operator: "equals", domains: "Clinical", specialist_required: "", rule_ids: "R2", engine_actions: "", values: [{ value: "Current", loadable: true, rule_id: "R2" }] },
  ];
  render(<ClinicalFlagsFieldset markers={markers} flags={{ Retired_Field: "Recorded", Inert: "Exact", Changed: "Previous" }} onSet={onSet} onClear={onClear} />);
  for (const [field, value] of [["Retired_Field", "Recorded"], ["Inert", "Exact"], ["Changed", "Previous"]]) {
    expect(screen.getByText(`${field}: ${value}`)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: `Clear loaded flag ${field}` }));
    expect(onClear).toHaveBeenCalledWith(field);
  }
  expect(onSet).not.toHaveBeenCalled();
});

it("preserves a late loaded multi-value flag through the native form adapter and still clears explicitly", async () => {
  HTMLElement.prototype.scrollIntoView = vi.fn();
  const onSet = vi.fn();
  const onClear = vi.fn();
  const markers: ClinicalMarker[] = [{ trigger_field: "Multiple", trigger_operator: "in_list", domains: "Clinical", specialist_required: "", rule_ids: "R1,R2", engine_actions: "", values: [
    { value: "First", loadable: true, rule_id: "R1" }, { value: "Second", loadable: true, rule_id: "R2" },
  ] }];
  const { rerender } = render(<form><ClinicalFlagsFieldset markers={markers} flags={{}} onSet={onSet} onClear={onClear} /></form>);
  rerender(<form><ClinicalFlagsFieldset markers={markers} flags={{ Multiple: "Recorded previous value" }} onSet={onSet} onClear={onClear} /></form>);
  await waitFor(() => expect(screen.getByRole("combobox", { name: "Multiple" })).toHaveTextContent("Recorded previous value"));
  expect(onSet).not.toHaveBeenCalled();
  screen.getByRole("combobox", { name: "Multiple" }).focus();
  await userEvent.keyboard("{ArrowDown}");
  await userEvent.click(screen.getByRole("option", { name: "not set" }));
  expect(onClear).toHaveBeenCalledWith("Multiple");
  expect(onSet).not.toHaveBeenCalled();
  rerender(<form><ClinicalFlagsFieldset markers={markers} flags={{ Multiple: "" }} onSet={onSet} onClear={onClear} /></form>);
  expect(screen.getByText("Multiple: (empty value)")).toBeInTheDocument();
  expect(onSet).not.toHaveBeenCalled();
});
