import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { SuspectedAllergenFieldset } from "./suspected-allergen-fieldset";
import type { Allergen } from "@/lib/types";

// fireEvent rather than user-event: the library is not a dependency of this project and
// two clicks do not justify adding one.
const options: Allergen[] = [
  { allergen_group: "Peanut", corpus_tag: "Peanut", screens: true, provider_recipe_matches: 1, note: "" },
  { allergen_group: "Milk", corpus_tag: "Milk", screens: true, provider_recipe_matches: 1, note: "" },
  { allergen_group: "Tree nuts", corpus_tag: null, screens: false, provider_recipe_matches: 0, note: "provider recipe gap" },
  { allergen_group: "Mustard", corpus_tag: null, screens: true, provider_recipe_matches: 89, note: "89 provider recipes; coverage is incomplete" },
];

describe("SuspectedAllergenFieldset", () => {
  it("says it ranks down rather than excludes", () => {
    render(<SuspectedAllergenFieldset options={options} selected={[]} declared={[]} onToggle={() => {}} />);
    // The whole safety point: an operator must not read this as protection.
    expect(screen.getByText(/Known matches to suspected allergens rank down without exclusion/i)).toBeInTheDocument();
  });

  it("offers a group that is already declared, but marks it superseded", () => {
    render(<SuspectedAllergenFieldset options={options} selected={[]} declared={["Peanut"]} onToggle={() => {}} />);
    expect(screen.getByRole("button", { name: /Peanut/ })).toBeDisabled();
    expect(screen.getByRole("button", { name: /Peanut/ })).toHaveAttribute("title", "Already declared confirmed; that declaration takes precedence over suspicion");
    expect(screen.getByText(/already declared/i)).toBeInTheDocument();
  });

  it("distinguishes a legacy tag gap from ingredient-backed coverage", () => {
    render(<SuspectedAllergenFieldset options={options} selected={[]} declared={[]} onToggle={() => {}} />);
    expect(screen.getByText("Tree nuts - provider recipe gap")).toHaveClass("border-dashed");
    expect(screen.getByText("Mustard - limited matching evidence")).not.toHaveClass("border-dashed");
    const mustard = screen.getByRole("button", { name: "Mustard - limited matching evidence" });
    expect(mustard).toHaveAttribute("title", expect.stringContaining("coverage is incomplete"));
    expect(mustard).toHaveAttribute("title", expect.stringContaining("89 provider recipes"));
    expect(screen.getByRole("button", { name: "Milk - limited matching evidence" })).toHaveAttribute("title", "");
    expect(screen.queryByText(/not screened/)).not.toBeInTheDocument();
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
