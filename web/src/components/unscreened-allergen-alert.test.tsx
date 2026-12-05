import { render, screen } from "@testing-library/react";
import { expect, it } from "vitest";
import { UnscreenedAllergenAlert } from "./unscreened-allergen-alert";

it("reports the provider gap without claiming zero exclusions across every source", () => {
  render(<UnscreenedAllergenAlert groups={["Tree nuts", "Crustacean/Mollusc"]} />);
  const alert = screen.getByRole("alert");
  expect(alert).toHaveTextContent("Provider recipe matching unavailable");
  expect(alert).toHaveTextContent("Current case-source policies are assessed separately");
  expect(alert).toHaveTextContent("do not establish allergen-free results");
  expect(alert).not.toHaveTextContent("excluded zero");
  expect(alert).toHaveTextContent("cross-contact");
});
