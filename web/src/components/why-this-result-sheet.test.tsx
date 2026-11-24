import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import { WhyThisResultSheet } from "./why-this-result-sheet";
import type { EngineResult } from "@/lib/types";

describe("WhyThisResultSheet", () => {
  it("does not present an unrun selection as a measured empty pool", async () => {
    const result: EngineResult = {
      recipes: [], active_target: "", target_reason: "Target not selected: recipe selection is on hold.",
      recipe_hold: { code: "swallowing-specialist-review", message: "Recipes are on hold." },
      steps: [{step:3,name:"Swallowing specialist review",kind:"hard_filter",execution:"not_run_due_to_hold",candidates_in:-1,candidates_out:-1}],
    };
    render(<WhyThisResultSheet result={result} />);
    await userEvent.click(screen.getByRole("button", {name:"Why this result"}));
    expect(screen.getByText("Target: not selected")).toBeInTheDocument();
    expect(screen.getByText("Selection not run: recipes are on hold.")).toBeInTheDocument();
    expect(screen.queryByText(/in -> .*out/)).not.toBeInTheDocument();
  });
});
