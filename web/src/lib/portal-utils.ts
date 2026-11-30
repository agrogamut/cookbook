import type { PaymentStatus } from "./portal-types";

const indiaTimeZone = "Asia/Kolkata";

export const registrationReceiptKey = "madamgy.consultation.receipt";

export function rememberedRegistrationToken(): string {
  try {
    const receipt = JSON.parse(sessionStorage.getItem(registrationReceiptKey) ?? "null");
    return typeof receipt?.token === "string" && /^[a-f0-9]{64}$/.test(receipt.token)
      ? receipt.token
      : "";
  } catch {
    return "";
  }
}

export function subscribeToRegistrationReceipt(notify: () => void) {
  window.addEventListener("storage", notify);
  return () => window.removeEventListener("storage", notify);
}

function indiaParts(value: Date) {
  const parts = new Intl.DateTimeFormat("en-CA", {
    timeZone: indiaTimeZone,
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
  }).formatToParts(value);
  return Object.fromEntries(parts.filter((part) => part.type !== "literal").map((part) => [part.type, part.value]));
}

export function indiaCalendarDate(now = new Date()): Date {
  const parts = indiaParts(now);
  return new Date(Number(parts.year), Number(parts.month) - 1, Number(parts.day));
}

export function calendarDayValue(date: Date): string {
  return [date.getFullYear(), String(date.getMonth() + 1).padStart(2, "0"), String(date.getDate()).padStart(2, "0")].join("-");
}

export function formatDayFirstDate(value: string): string {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(value);
  return match ? `${match[3]}/${match[2]}/${match[1]}` : "";
}

export function parseDayFirstDate(value: string): string | null {
  const match = /^(\d{2})\/?(\d{2})\/?(\d{4})$/.exec(value);
  if (!match || ![8, 10].includes(value.length)) return null;
  const iso = `${match[3]}-${match[2]}-${match[1]}`;
  const date = new Date(`${iso}T00:00:00Z`);
  return Number.isFinite(date.getTime()) && date.toISOString().slice(0, 10) === iso
    ? iso
    : null;
}

export function indiaTimeValue(value: string): string {
  const parts = indiaParts(new Date(value));
  return `${parts.hour}:${parts.minute}`;
}

export function indiaDateTimeInput(value: string): string {
  const parts = indiaParts(new Date(value));
  return `${parts.year}-${parts.month}-${parts.day}T${parts.hour}:${parts.minute}`;
}

export function indiaDateFromInstant(value: string): Date {
  const parts = indiaParts(new Date(value));
  return new Date(Number(parts.year), Number(parts.month) - 1, Number(parts.day));
}

export function indiaInstant(day: string, time: string): string {
  return `${day}T${time}:00+05:30`;
}

export function calendarDate(now = new Date()): string {
  return new Intl.DateTimeFormat("en-CA", {
    timeZone: indiaTimeZone,
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
  }).format(now);
}

/** Completed calendar months, with the original birth day as the monthly boundary. */
export function ageFromBirth(
  date: string,
  asOf = calendarDate(),
): string | null {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(date) || date > asOf) return null;
  const [year, month, day] = date.split("-").map(Number);
  const birth = new Date(Date.UTC(year, month - 1, day));
  if (
    year < 1900 ||
    birth.getUTCFullYear() !== year ||
    birth.getUTCMonth() !== month - 1 ||
    birth.getUTCDate() !== day
  )
    return null;
  const [y, m, d] = asOf.split("-").map(Number);
  const months = (y - year) * 12 + m - month - (d < day ? 1 : 0);
  if (months < 0) return null;
  if (months === 0) return "Under 1 month";
  const years = Math.floor(months / 12),
    remainder = months % 12;
  return [
    years ? `${years} year${years === 1 ? "" : "s"}` : "",
    remainder ? `${remainder} month${remainder === 1 ? "" : "s"}` : "",
  ]
    .filter(Boolean)
    .join(", ");
}
export function money(paise: number | null, currency = "INR"): string {
  return paise === null
    ? "Not set"
    : new Intl.NumberFormat("en-IN", {
        style: "currency",
        currency,
        maximumFractionDigits: 2,
      }).format(paise / 100);
}
export const paymentLabels: Record<PaymentStatus, string> = {
  unpaid: "Unpaid",
  pending: "Pending",
  authorized: "Awaiting capture",
  paid: "Paid",
  failed: "Failed",
  partially_refunded: "Partially refunded",
  reconciliation_required: "Payment requires review",
  refunded: "Refunded",
};
export function newRegistrationToken(): string {
  return Array.from(crypto.getRandomValues(new Uint8Array(32)), (b) =>
    b.toString(16).padStart(2, "0"),
  ).join("");
}
export function errorMessage(error: unknown): string {
  return error instanceof Error
    ? error.message
    : "The request failed. Please try again.";
}


const familyAccessGrantKey = "madamgy.family.access";
let temporaryAccessGrant = "";

export function rememberedFamilyAccessGrant(): string {
  try {
    const value = sessionStorage.getItem(familyAccessGrantKey) ?? temporaryAccessGrant;
    return /^[a-f0-9]{64}$/.test(value) ? value : "";
  } catch {
    return temporaryAccessGrant;
  }
}

export function importFamilyAccessGrant() {
  const params = new URLSearchParams(window.location.hash.slice(1));
  if (!params.has("access")) return;
  const value = params.get("access") ?? "";
  window.history.replaceState(null, "", window.location.pathname + window.location.search);
  if (!/^[a-f0-9]{64}$/.test(value)) return;
  temporaryAccessGrant = value;
  try { sessionStorage.setItem(familyAccessGrantKey, value); } catch { /* Keep access in memory for this page. */ }
  window.dispatchEvent(new Event("storage"));
}

export function clearFamilyAccessGrant() {
  temporaryAccessGrant = "";
  try { sessionStorage.removeItem(familyAccessGrantKey); } catch { /* Storage may be unavailable. */ }
  window.dispatchEvent(new Event("storage"));
}
