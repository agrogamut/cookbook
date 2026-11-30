import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { FamilyRegistrationCard } from "./family-portal";
import type { FamilyRegistration } from "@/lib/portal-types";

const registration: FamilyRegistration = {
  id: "registration-1",
  child_name: "Child One",
  date_of_birth: "2022-05-01",
  registration_status: "new",
  payment_status: "paid",
  amount_paise: 1000,
  currency: "INR",
  doctor_name: "Doctor One",
  appointment_id: null,
  appointment_status: null,
  appointment_starts_at: null,
  appointment_ends_at: null,
  appointment_hold_expires_at: null,
  book1_release_id: null,
  book1_status: null,
  book2_release_id: null,
  book2_status: null,
  book_pair_verified: false,
  created_at: "2026-09-25T00:00:00Z",
};

function renderCard(value: FamilyRegistration, onDownload = vi.fn()) {
  render(<FamilyRegistrationCard registration={value} onPay={vi.fn()} onBook={vi.fn()} onDownload={onDownload} onCancel={vi.fn()} />);
  return onDownload;
}

describe("FamilyRegistrationCard", () => {
  it("shows an honest gap without an approved matching pair", () => {
    renderCard(registration);
    expect(screen.queryByRole("button", { name: /download/i })).toBeNull();
    expect(screen.getByText("Book 1: not available")).toBeInTheDocument();
    expect(screen.getByText("Book 2: not available")).toBeInTheDocument();
    expect(screen.getByText("An approved matching pair is not available.")).toBeInTheDocument();
    expect(screen.getByText("Date of birth: 01/05/2022")).toBeInTheDocument();
  });

  it("downloads each copy of a verified approved pair", () => {
    const onDownload = renderCard({
      ...registration, book_pair_verified: true,
      book1_release_id: "pair-book1", book1_status: "approved",
      book2_release_id: "pair-book2", book2_status: "approved",
    });
    expect(screen.queryByText("An approved matching pair is not available.")).toBeNull();
    const buttons = screen.getAllByRole("button", { name: "Download", exact: true });
    expect(buttons).toHaveLength(2);
    fireEvent.click(buttons[0]);
    fireEvent.click(buttons[1]);
    expect(onDownload.mock.calls).toEqual([["pair-book1"], ["pair-book2"]]);
  });

  it.each([
    { book_pair_verified: undefined, book1_release_id: "old-1", book1_status: "approved", book2_release_id: "old-2", book2_status: "approved" },
    { book_pair_verified: true, book1_release_id: "partial-1", book1_status: "approved", book2_release_id: null, book2_status: null },
    { book_pair_verified: true, book1_release_id: "approved-1", book1_status: "approved", book2_release_id: "unapproved-2", book2_status: "pending_admin" },
    { book_pair_verified: false, book1_release_id: "old-1", book1_status: "rejected", book2_release_id: null, book2_status: null },
  ] as const)("withholds incomplete or unverified release metadata", (fields) => {
    renderCard({ ...registration, ...fields });
    expect(screen.queryByRole("button", { name: /download/i })).toBeNull();
    expect(screen.queryByText(/pending admin|rejected/)).toBeNull();
    expect(screen.getByText("An approved matching pair is not available.")).toBeInTheDocument();
  });

  it("requires a new time before payment after a rejected request", () => {
    renderCard({ ...registration, payment_status: "failed", appointment_status: "rejected" });
    expect(screen.queryByRole("button", { name: /pay/i })).toBeNull();
    expect(screen.getByRole("button", { name: /book a consultation/i })).toBeInTheDocument();
  });
});

it("shows a current pending meeting link to the signed-in family", () => {
  renderCard({ ...registration, appointment_status: "paid_pending_admin", meeting_url: "https://meet.example.invalid/private" });
  expect(screen.getByRole("link", { name: "Join call" })).toHaveAttribute("href", "https://meet.example.invalid/private");
});
