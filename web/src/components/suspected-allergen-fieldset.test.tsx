import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { SuspectedAllergenFieldset } from "./suspected-allergen-fieldset";
import type { Allergen } from "@/lib/types";

// fireEvent rather than user-event: the library is not a dependency of this project and
// two clicks do not justify adding one.
const options: Allergen[] = [
  { allergen_group: "Peanut", corpus_tag: "Peanut", screens: true, note: "" },
  { allergen_group: "Milk", corpus_tag: "Milk", screens: true, note: "" },
  { allergen_group: "Tree nuts", corpus_tag: null, screens: false, note: "no corpus tag" },
];

describe("SuspectedAllergenFieldset", () => {
  it("says it ranks down rather than excludes", () => {
    render(<SuspectedAllergenFieldset options={options} selected={[]} declared={[]} onToggle={() => {}} />);
    // The whole safety point: an operator must not read this as protection.
    expect(screen.getByText(/never excluded/i)).toBeInTheDocument();
  });

  it("offers a group that is already declared, but marks it superseded", () => {
    render(<SuspectedAllergenFieldset options={options} selected={[]} declared={["Peanut"]} onToggle={() => {}} />);
    expect(screen.getByRole("button", { name: /Peanut/ })).toBeDisabled();
    expect(screen.getByText(/already declared/i)).toBeInTheDocument();
  });

  it("marks a group with no corpus tag without claiming complete screening", () => {
    render(<SuspectedAllergenFieldset options={options} selected={[]} declared={[]} onToggle={() => {}} />);
    expect(screen.getByText(/Tree nuts - no corpus tag/)).toBeInTheDocument();
  });

  it("does not claim a confirmed unscreened group is covered", () => {
    render(<SuspectedAllergenFieldset options={options} selected={[]} declared={["Tree nuts"]} onToggle={() => {}} />);
    const group = screen.getByRole("button", { name: /Tree nuts/ });
    expect(group).toBeDisabled();
    expect(group).toHaveAttribute("title", "Already declared confirmed; that declaration takes precedence over suspicion");
    expect(screen.queryByText(/which is a hard filter/)).not.toBeInTheDocument();
  });

  it("toggles a selectable group", () => {
    const onToggle = vi.fn();
    render(<SuspectedAllergenFieldset options={options} selected={[]} declared={[]} onToggle={onToggle} />);
    fireEvent.click(screen.getByRole("button", { name: /Milk/ }));
    expect(onToggle).toHaveBeenCalledWith("Milk");
  });

  it("does not toggle a group already declared confirmed", () => {
    const onToggle = vi.fn();
    render(<SuspectedAllergenFieldset options={options} selected={[]} declared={["Peanut"]} onToggle={onToggle} />);
    fireEvent.click(screen.getByRole("button", { name: /Peanut/ }));
    expect(onToggle).not.toHaveBeenCalled();
  });
});
