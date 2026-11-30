import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { FamilyPortal } from "./family-portal";
import { createFamilyAppointment, familyMe, listFamilyRegistrations } from "@/lib/api";
import type { FamilyRegistration } from "@/lib/portal-types";

const { router } = vi.hoisted(() => ({ router: { replace: vi.fn() } }));
vi.mock("next/navigation", () => ({ useRouter: () => router }));
vi.mock("@/lib/api", () => ({
  familyMe: vi.fn(),
  listFamilyRegistrations: vi.fn(),
  createFamilyAppointment: vi.fn(),
  listFamilyAvailability: vi.fn(),
}));
vi.mock("./appointment-wizard", () => ({
  AppointmentWizard: ({ onBook }: { onBook: (choice: { starts_at: string; ends_at: string }) => Promise<void> }) => (
    <button onClick={() => void onBook({ starts_at: "2026-12-01T10:00:00Z", ends_at: "2026-12-01T10:30:00Z" })}>Choose test time</button>
  ),
}));

const registration: FamilyRegistration = {
  id: "registration-1", child_name: "Test Child", date_of_birth: "2022-05-01",
  registration_status: "new", payment_status: "paid", amount_paise: 23700, currency: "INR",
  doctor_name: "", appointment_id: null, appointment_status: null,
  appointment_starts_at: null, appointment_ends_at: null, appointment_hold_expires_at: null,
  book1_release_id: null, book1_status: null, book2_release_id: null, book2_status: null,
  book_pair_verified: false, created_at: "2026-09-25T00:00:00Z",
};

beforeEach(() => {
  vi.resetAllMocks();
  vi.mocked(familyMe).mockResolvedValue({ id: "family", name: "Guardian", email: "", active: true, registration_id: registration.id });
});

describe("family booking messages", () => {
  it.each([
    { payment: "paid", status: "paid_pending_admin", dialog: /payment has been received/i, result: /payment received.*awaiting confirmation/i },
    { payment: "unpaid", status: "awaiting_payment", dialog: /payment is required/i, result: /time held.*complete payment/i },
    { payment: "unpaid", status: "paid_pending_admin", dialog: /payment is required/i, result: /payment received.*awaiting confirmation/i },
    { payment: "paid", status: "awaiting_payment", dialog: /payment has been received/i, result: /time held.*complete payment/i },
    { payment: "paid", status: "unexpected_status", dialog: /payment has been received/i, result: /consultation request submitted.*check the status/i },
  ] as const)("uses the payment state and returned appointment status", async ({ payment, status, dialog, result }) => {
    vi.mocked(listFamilyRegistrations).mockResolvedValue([{ ...registration, payment_status: payment }]);
    vi.mocked(createFamilyAppointment).mockResolvedValue({ id: "appointment-1", status });
    render(<FamilyPortal />);

    fireEvent.click(await screen.findByRole("button", { name: "Book a consultation" }));
    expect(screen.getByText(dialog)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Choose test time" }));
    expect(await screen.findByText(result)).toBeInTheDocument();
    expect(createFamilyAppointment).toHaveBeenCalledWith({
      registration_id: registration.id,
      starts_at: "2026-12-01T10:00:00Z",
      ends_at: "2026-12-01T10:30:00Z",
    });
  });
});
