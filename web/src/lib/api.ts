import type { RefundReview } from "./portal-types";
import type {
  ChildProfile, EngineResult, RecipeDetail, Ingredient, NutritionDiscrepancy,
  Gap, ImportRun, Region, Cuisine, NutritionTarget, Book1Block,
  Allergen, ClinicalMarker, ReferenceEnums, StoredProfile, EngineInputResult, SpecialCareCondition,
  MatchCandidate, StoredProfileAllergen, StoredProfileGrowth, StoredProfileCondition, RecordedGrowthPlan,
} from "./types";
import type {
  StaffAccount, Registration, RegistrationList, ConsultationSettings, PublicSettings,
  CheckoutOrder, CheckoutConfirmation, IntakeInput, GuardianAccount,
  AvailabilityBlock, FreeInterval, Appointment, BookRelease, FamilyRegistration,
  PublicRegistrationStatus, DoctorWalletData, WalletBalance, Withdrawal, PayoutDestination,
} from "./portal-types";

/** Resolve the API base URL, tolerating an address given without a scheme.
 *
 *  Render's Blueprint supplies one service's address to another as a bare host
 *  ("madamgy-api.onrender.com"), because a service can be reached over more than one scheme.
 *  fetch() reads a scheme-less string as a *relative path*, so the call would quietly go to
 *  the console's own origin and 404 -- a failure that looks like a missing endpoint rather
 *  than a misconfigured URL. Resolving it here keeps the blueprint self-wiring instead of
 *  needing the full URL pasted in by hand, and re-pasted after any rename.
 *
 *  A local address keeps http, because a dev machine has no certificate. */
export function resolveBaseUrl(raw: string): string {
  const trimmed = raw.trim().replace(/\/+$/, "");
  if (/^https?:\/\//i.test(trimmed)) return trimmed;
  if (/^(localhost|127\.0\.0\.1|\[::1\])(:\d+)?$/i.test(trimmed)) return `http://${trimmed}`;
  return `https://${trimmed}`;
}

const BASE_URL = "";

export class ApiError extends Error {
  constructor(public status: number, message: string) {
    super(message);
    this.name = "ApiError";
  }
}

export async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await apiFetch(`${BASE_URL}${path}`, {
    ...init,
    headers: { "Content-Type": "application/json", ...init?.headers },
  });
  if (!res.ok) throw await requestError(res);
  return res.json() as Promise<T>;
}

async function requestError(res: Response): Promise<ApiError> {
  const body: unknown = await res.json().catch(() => null);
  if (body && typeof body === "object" && "error" in body &&
      typeof body.error === "string" && body.error.trim()) {
    return new ApiError(res.status, body.error);
  }
  // Proxies can return HTML or no body, and HTTP/2 has no status text.
  return new ApiError(res.status, `Request failed (HTTP ${res.status}). Please try again.`);
}

export const signIn = (email: string, password: string) => request<StaffAccount>("/api/auth/login", { method: "POST", body: JSON.stringify({ email, password }) });
export const signOut = () => request<{ ok: boolean }>("/api/auth/logout", { method: "POST", body: "{}" });
export const changePassword = (current_password: string, password: string) => request<{ ok: boolean }>("/api/auth/password", { method: "POST", body: JSON.stringify({ current_password, password }) });
export const getPublicSettings = () => request<PublicSettings>("/api/public/settings");
export const registerConsultation = (input: IntakeInput) => request<{ id: string }>("/api/public/registrations", { method: "POST", body: JSON.stringify(input) });
export const getRegistrationStatus = (id: string, token: string) => request<PublicRegistrationStatus>(`/api/public/registrations/${encodeURIComponent(id)}`, { headers: { "X-Registration-Token": token } });
export const listPublicDoctors = () => request<{ id: string; name: string }[]>("/api/public/doctors");
export const listPublicAvailability = (date: string, doctorID = "") => request<FreeInterval[]>(`/api/public/availability?date=${encodeURIComponent(date)}${doctorID ? `&doctor_id=${encodeURIComponent(doctorID)}` : ""}`);
export const createPublicAppointment = (id: string, token: string, input: { doctor_id?: string; starts_at: string; ends_at: string }) => request<{ id: string; status: string; hold_expires_at: string }>(`/api/public/registrations/${encodeURIComponent(id)}/appointment`, { method: "POST", headers: { "X-Registration-Token": token }, body: JSON.stringify({ registration_id: id, ...input }) });
export const cancelPublicAppointment = (id: string, appointmentID: string, token: string) => request<{ ok: boolean }>(`/api/public/registrations/${encodeURIComponent(id)}/appointment/${encodeURIComponent(appointmentID)}/cancel`, { method: "POST", headers: { "X-Registration-Token": token }, body: "{}" });
export const createCheckoutOrder = (id: string, token: string) => itemizedOrder(`/api/public/registrations/${encodeURIComponent(id)}/order/itemized-v1`, { method: "POST", headers: { "X-Registration-Token": token }, body: "{}" });
export const verifyCheckout = (id: string, token: string, result: CheckoutConfirmation) => request<PublicRegistrationStatus>(`/api/public/registrations/${encodeURIComponent(id)}/verify`, { method: "POST", headers: { "X-Registration-Token": token }, body: JSON.stringify(result) });
export const listRegistrations = (query: URLSearchParams) => request<RegistrationList>(`/api/registrations?${query}`);
export async function listAllRegistrations(): Promise<Registration[]> {
  const items: Registration[] = [];
  for (let page = 1; page <= 100000; page += 1) {
    const result = await listRegistrations(new URLSearchParams({ page: String(page) }));
    items.push(...result.items);
    if (result.items.length === 0 || items.length >= result.total) return items;
  }
  throw new Error("The registration list is too large to load.");
}
export const getRegistration = (id: string) => request<Registration>(`/api/registrations/${encodeURIComponent(id)}`);
export const updateRegistration = (id: string, values: Partial<Pick<Registration, "guardian_name" | "child_name" | "date_of_birth" | "phone" | "email" | "status" | "notes">> & { assigned_doctor_id?: string | null }) => request<Registration>(`/api/registrations/${encodeURIComponent(id)}`, { method: "PATCH", body: JSON.stringify(values) });
export const listStaff = () => request<StaffAccount[]>("/api/admin/staff");
export const createDoctor = (name: string, email: string, password: string) => request<StaffAccount>("/api/admin/staff", { method: "POST", body: JSON.stringify({ name, email, password }) });
export const updateDoctor = (id: string, name: string, active: boolean) => request<{ ok: boolean }>(`/api/admin/staff/${encodeURIComponent(id)}`, { method: "PATCH", body: JSON.stringify({ name, active }) });
export const resetDoctorPassword = (id: string, password: string) => request<{ ok: boolean }>(`/api/admin/staff/${encodeURIComponent(id)}/password`, { method: "POST", body: JSON.stringify({ password }) });
export const getConsultationSettings = () => request<ConsultationSettings>("/api/admin/settings");
export const saveConsultationSettings = (amount_paise: number | null, payments_enabled: boolean) => request<ConsultationSettings>("/api/admin/settings", { method: "PUT", body: JSON.stringify({ amount_paise, payments_enabled }) });
export const listGuardians = () => request<GuardianAccount[]>("/api/admin/guardians");
export const attachRegistrationToGuardian = (registrationID: string, guardianID: string) => request<{ guardian_id: string }>(`/api/admin/registrations/${encodeURIComponent(registrationID)}/guardian`, { method: "PATCH", body: JSON.stringify({ guardian_id: guardianID }) });

export const familyChildAccess = (child_name: string, date_of_birth: string, token: string, guardian_name: string) => request<GuardianAccount>("/api/family/auth/access", { method: "POST", body: JSON.stringify({ child_name, date_of_birth, token, guardian_name }) });
export const familySignOut = () => request<{ ok: boolean }>("/api/family/auth/logout", { method: "POST", body: "{}" });
export const familyMe = () => request<GuardianAccount>("/api/family/auth/me");
export const listFamilyRegistrations = () => request<FamilyRegistration[]>("/api/family/registrations");
export const createFamilyRegistration = (input: { child_name: string; date_of_birth: string; phone: string }) => request<{ id: string }>("/api/family/registrations", { method: "POST", body: JSON.stringify(input) });
export const attachFamilyRegistration = (token: string, id?: string) => request<{ id: string }>(id ? `/api/family/registrations/${encodeURIComponent(id)}/attach` : "/api/family/registrations/attach", { method: "POST", body: JSON.stringify({ token }) });
export const listFamilyAvailability = (date: string, doctorID = "") => request<FreeInterval[]>(`/api/family/availability?date=${encodeURIComponent(date)}${doctorID ? `&doctor_id=${encodeURIComponent(doctorID)}` : ""}`);
export const createFamilyAppointment = (input: { registration_id: string; doctor_id?: string; starts_at: string; ends_at: string }) => request<{ id: string; status: string }>("/api/family/appointments", { method: "POST", body: JSON.stringify(input) });
export const cancelFamilyAppointment = (id: string) => request<{ ok: boolean }>(`/api/family/appointments/${encodeURIComponent(id)}/cancel`, { method: "POST", body: "{}" });
export const createFamilyOrder = (id: string) => itemizedOrder(`/api/family/registrations/${encodeURIComponent(id)}/order/itemized-v1`, { method: "POST", body: "{}" });
export const verifyFamilyCheckout = (id: string, result: CheckoutConfirmation) => request<FamilyRegistration>(`/api/family/registrations/${encodeURIComponent(id)}/verify`, { method: "POST", body: JSON.stringify(result) });
export const downloadFamilyBook = async (id: string): Promise<Blob> => {
  const res = await apiFetch(`${BASE_URL}/api/family/book-releases/${encodeURIComponent(id)}/download`);
  if (!res.ok) throw await requestError(res);
  return res.blob();
};

export const listAvailability = (doctorID = "") => request<AvailabilityBlock[]>(`/api/availability${doctorID ? `?doctor_id=${encodeURIComponent(doctorID)}` : ""}`);
export const saveAvailability = (input: { id?: string; doctor_id?: string; starts_at: string; ends_at: string; active?: boolean }) => request<{ ok: boolean }>(input.id ? `/api/availability/${encodeURIComponent(input.id)}` : "/api/availability", { method: input.id ? "PUT" : "POST", body: JSON.stringify(input) });
export const revokeAvailability = (id: string) => request<{ ok: boolean }>(`/api/availability/${encodeURIComponent(id)}`, { method: "DELETE" });
export const listAppointments = () => request<Appointment[]>("/api/appointments");
export const createAdminAppointment = (input: { registration_id: string; doctor_id: string; starts_at: string; ends_at: string }) => request<{ id: string; status: string }>("/api/admin/appointments", { method: "POST", body: JSON.stringify(input) });
export const refundAppointment = (id: string) => request<{ refund_id: string; message: string }>(`/api/admin/appointments/${encodeURIComponent(id)}/refund`, { method: "POST", body: "{}" });
export const decideAppointment = (id: string, input: { action: "confirm" | "reject" | "cancel" | "reschedule"; doctor_id?: string; starts_at?: string; ends_at?: string }) => request<{ ok: boolean }>(`/api/admin/appointments/${encodeURIComponent(id)}/decision`, { method: "POST", body: JSON.stringify(input) });
export const listBookReleases = (registrationID = "") => request<BookRelease[]>(`/api/book-releases${registrationID ? `?registration_id=${encodeURIComponent(registrationID)}` : ""}`);
export const decideBookRelease = (id: string, action: "approve" | "reject") => request<{ status: string }>(`/api/admin/book-releases/${encodeURIComponent(id)}`, { method: "PATCH", body: JSON.stringify({ action }) });
export const downloadStaffBookRelease = async (id: string): Promise<Blob> => {
  const res = await apiFetch(`${BASE_URL}/api/book-releases/${encodeURIComponent(id)}/pdf`);
  if (!res.ok) throw await requestError(res);
  return res.blob();
};

export function search(profile: ChildProfile): Promise<EngineResult> {
  return request<EngineResult>("/api/search", { method: "POST", body: JSON.stringify(profile) });
}

export function getRecipe(recipeId: string): Promise<RecipeDetail> {
  return request<RecipeDetail>(`/api/recipes/${encodeURIComponent(recipeId)}`);
}

export function listIngredients(limit = 100): Promise<Ingredient[]> {
  return request<Ingredient[]>(`/api/ingredients?limit=${limit}`);
}

export function getNutritionAudit(): Promise<NutritionDiscrepancy[]> {
  return request<NutritionDiscrepancy[]>("/api/audit/nutrition");
}

export function getGaps(): Promise<Gap[]> {
  return request<Gap[]>("/api/gaps");
}

export function getRuns(): Promise<ImportRun[]> {
  return request<ImportRun[]>("/api/runs");
}

export function getRegions(): Promise<Region[]> {
  return request<Region[]>("/api/reference/regions");
}

export function getCuisines(): Promise<Cuisine[]> {
  return request<Cuisine[]>("/api/reference/cuisines");
}

export function getNutritionTargets(): Promise<NutritionTarget[]> {
  return request<NutritionTarget[]>("/api/reference/nutrition-targets");
}

export function getAllergens(): Promise<Allergen[]> {
  return request<Allergen[]>("/api/reference/allergens");
}

export function getClinicalMarkers(): Promise<ClinicalMarker[]> {
  return request<ClinicalMarker[]>("/api/reference/clinical-markers");
}

export function getNutritionMarkers(): Promise<string[]> {
  return request<string[]>("/api/reference/nutrition-markers");
}

export interface PlannerTableChoice {
  title: string;
  header: string[];
  instructions: string[] | null;
  rows: { id: string; cells: string[]; blank_row?: number; suppressed_under_hold: boolean }[];
}

export function getPlannerRows(): Promise<PlannerTableChoice[]> {
  return request<PlannerTableChoice[]>("/api/reference/planner-rows");
}

export function getEnums(): Promise<ReferenceEnums> {
  return request<ReferenceEnums>("/api/reference/enums");
}

export function getBook1Blocks(): Promise<Book1Block[]> {
  return request<Book1Block[]>("/api/reference/book1-blocks");
}

export function getProfile(childID: string): Promise<StoredProfile> {
  return request<StoredProfile>(`/api/profiles/${encodeURIComponent(childID)}`);
}

export function putGrowthMetadata(childID: string, growth_revision: string, visits: {
  measured_on: string; measurement_position: string | null; edema: boolean | null;
}[]): Promise<{ growth_revision: string }> {
  return request(`/api/profiles/${encodeURIComponent(childID)}/growth-metadata`, {
    method: "PUT", body: JSON.stringify({ growth_revision, visits }),
  });
}

export function putProfile(childID: string, body: StoredProfile): Promise<StoredProfile> {
  return request<StoredProfile>(`/api/profiles/${encodeURIComponent(childID)}`, {
    method: "PUT",
    body: JSON.stringify(body),
  });
}

/** Returns the engine query derived from a stored profile, plus the stored facts the
 *  conversion dropped. Prefer this over getProfile when populating the search form: the
 *  form's fields are engine-query fields, and the dropped list is what stops the form
 *  looking like the whole profile. */
export function getProfileEngineInput(childID: string): Promise<EngineInputResult> {
  return request<EngineInputResult>(
    `/api/profiles/${encodeURIComponent(childID)}/engine-input`);
}

/** Looks for an existing stored profile that might already be this child -- exact case_id,
 *  or exact date_of_birth plus a case/whitespace-insensitive match on BOTH display_name and
 *  mother_name. Never a fuzzy or similarity match. Returns an empty array, never throws,
 *  when nothing is a plausible query (matching the server's own "nothing to search for"
 *  behavior) so callers don't need a special case for an empty form. */
export async function matchProfiles(query: {
  case_id?: string; display_name?: string; mother_name?: string; date_of_birth?: string;
}): Promise<MatchCandidate[]> {
  const params = new URLSearchParams();
  if (query.case_id) params.set("case_id", query.case_id);
  if (query.display_name) params.set("display_name", query.display_name);
  if (query.mother_name) params.set("mother_name", query.mother_name);
  if (query.date_of_birth) params.set("date_of_birth", query.date_of_birth);
  return request<MatchCandidate[]>(`/api/profile-matches?${params.toString()}`);
}

export function getSpecialCareConditions(): Promise<SpecialCareCondition[]> {
  return request<SpecialCareCondition[]>("/api/reference/special-care-conditions");
}

/**
 * A book preview, plus what the book does not contain. `omissions` comes from the
 * X-Book-Omissions header rather than the body, because the body is the document itself.
 * An empty array means the API reported no omissions -- never that none were checked.
 */
export interface BookPreview {
  html: string;
  omissions: string[];
}

/** Thrown when the print pipeline has no browser. An operational fault, not a clinical one.
 *  Retrying changes nothing until a browser is installed. */
export class RendererUnavailableError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "RendererUnavailableError";
  }
}

/** Thrown when a browser was present and the print itself failed. Kept separate from
 *  RendererUnavailableError because this one may well be about the document: telling an
 *  operator nothing about the child changed would have them retry a data problem forever. */
export class PrintFailedError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "PrintFailedError";
  }
}

async function bookError(res: Response): Promise<Error> {
  const body = await res.json().catch(() => ({ error: res.statusText }));
  // No 409 case. It was the clinical stop gate's status and nothing returns it any more.
  if (res.status === 503) return new RendererUnavailableError(body.error ?? res.statusText);
  if (res.status === 500 && typeof body.error === "string" && body.error.startsWith("pdf render failed")) {
    return new PrintFailedError(body.error);
  }
  return new ApiError(res.status, body.error ?? res.statusText);
}

function omissionsOf(res: Response): string[] {
  const header = res.headers.get("X-Book-Omissions");
  if (!header) return [];
  return header.split(";").map((s) => s.trim()).filter(Boolean);
}

export async function getBookPreview(childID: string, book: "book1" | "book2"): Promise<BookPreview> {
  const res = await apiFetch(`${BASE_URL}/api/books/${encodeURIComponent(childID)}/${book}/preview`);
  if (!res.ok) throw await bookError(res);
  return { html: await res.text(), omissions: omissionsOf(res) };
}

export async function getBookPdf(childID: string, book: "book1" | "book2"): Promise<Blob> {
  const res = await apiFetch(`${BASE_URL}/api/books/${encodeURIComponent(childID)}/${book}.pdf`);
  if (!res.ok) throw await bookError(res);
  return res.blob();
}

/** One generation run: both of a child's books, from one profile read at one instant.
 *
 *  Omissions arrive split three ways. A profile omission is a fact about the child and holds
 *  for both books; a book omission is that book's own corpus coverage. Merging them would
 *  leave an operator unable to tell which of the two they are looking at. */
export interface BookSet {
  childID: string;
  asOf: string;
  book1Html: string;
  book2Html: string;
  profileOmissions: string[];
  book1Omissions: string[];
  book2Omissions: string[];
}

export async function getBookSet(childID: string): Promise<BookSet> {
  const res = await apiFetch(`${BASE_URL}/api/books/${encodeURIComponent(childID)}/preview`);
  if (!res.ok) throw await bookError(res);
  const body = await res.json();
  return {
    childID: body.child_id,
    asOf: body.as_of,
    book1Html: body.book1_html,
    book2Html: body.book2_html,
    // Defaulted rather than assumed: the API sends [] for each, and a client that renders a
    // count must not crash a whole preview over a missing list.
    profileOmissions: body.profile_omissions ?? [],
    book1Omissions: body.book1_omissions ?? [],
    book2Omissions: body.book2_omissions ?? [],
  };
}

/** Everything a book needs about one child, supplied inline.
 *
 *  No child id: generation does not require a saved profile, so an operator fills the form
 *  once and gets the books, and nothing about the child is written down. */
export interface GenerateInput {
  planner_rows?: string[];
  toilet_training_selected?: boolean;
  food_refusal_selected?: boolean;
  bed_wetting_selected?: boolean;
  recovery_selected?: boolean;
  child_id?: string;
  clinical_marker?: string;
  display_name?: string;
  case_id?: string;
  mother_name?: string;
  date_of_birth: string;
  sex?: string;
  language_id?: string;
  region_culture?: string;
  cuisine_code?: string;
  diet_type?: string;
  vegan?: boolean;
  religious_restriction?: string;
  budget_band?: string;
  max_prep_time_min?: number;
  max_cook_time_min?: number;
  allergens: StoredProfileAllergen[];
  conditions?: StoredProfileCondition[];
  growth?: StoredProfileGrowth[];
  growth_plan?: RecordedGrowthPlan;
  photo_data_uri?: string;
  photo_caption?: string;
  parents_photo_data_uri?: string;
  parents_photo_caption?: string;
  prescription_photo_data_uri?: string;
  prescription_photo_caption?: string;
}

/** One generation run from inline inputs. Returns both books. */
export async function generateBooks(input: GenerateInput): Promise<BookSet> {
  const res = await apiFetch(`${BASE_URL}/api/books/generate`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(input),
  });
  if (!res.ok) throw await bookError(res);
  const body = await res.json();
  return {
    childID: body.child_id,
    asOf: body.as_of,
    book1Html: body.book1_html,
    book2Html: body.book2_html,
    profileOmissions: body.profile_omissions ?? [],
    book1Omissions: body.book1_omissions ?? [],
    book2Omissions: body.book2_omissions ?? [],
  };
}

/** One book's print result from generateBooksPrinted. Exactly one of the two is set. */
export type BookPrint =
  | { pdf: Blob; error: null }
  | { pdf: null; error: RendererUnavailableError | PrintFailedError };

export interface PrintedBookSet {
  set: BookSet;
  book1: BookPrint;
  book2: BookPrint;
}

function decodePrint(raw: { pdf?: string; error?: { kind: string; message: string } } | undefined): BookPrint {
  if (raw?.pdf) {
    const bin = atob(raw.pdf);
    const bytes = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
    return { pdf: new Blob([bytes], { type: "application/pdf" }), error: null };
  }
  const message = raw?.error?.message ?? "no pdf returned";
  return {
    pdf: null,
    error: raw?.error?.kind === "unavailable"
      ? new RendererUnavailableError(message)
      : new PrintFailedError(message),
  };
}

/** One generation run, both books as HTML and as printed PDFs, from one request.
 *
 *  This replaced a /generate call followed by two per-book PDF calls. Each of those three
 *  requests assembled the whole set on the server, so every drafting and translation call ran
 *  three times per click. A print failure arrives per book inside a 200: the set assembled and
 *  its HTML still previews, so it is not a failed request. */
export async function generateBooksPrinted(input: GenerateInput, registrationID?: string, signal?: AbortSignal): Promise<PrintedBookSet> {
  const path = registrationID
    ? `${BASE_URL}/api/registrations/${encodeURIComponent(registrationID)}/book-releases`
    : `${BASE_URL}/api/books/generate.printed`;
  const res = await apiFetch(path, {
    method: "POST",
    signal,
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(input),
  });
  if (!res.ok) throw await bookError(res);
  const body = await res.json();
  return {
    set: {
      childID: body.child_id,
      asOf: body.as_of,
      book1Html: body.book1_html,
      book2Html: body.book2_html,
      profileOmissions: body.profile_omissions ?? [],
      book1Omissions: body.book1_omissions ?? [],
      book2Omissions: body.book2_omissions ?? [],
    },
    book1: decodePrint(body.book1_print),
    book2: decodePrint(body.book2_print),
  };
}

/** Both books as printed PDFs, in one zip. Two books, two files -- not one merged PDF, which
 *  would renumber Book 2's pages behind Book 1's. */
export async function getBookSetZip(childID: string): Promise<Blob> {
  const res = await apiFetch(`${BASE_URL}/api/books/${encodeURIComponent(childID)}/books.zip`);
  if (!res.ok) throw await bookError(res);
  return res.blob();
}

async function apiFetch(input: RequestInfo | URL, init?: RequestInit): Promise<Response> {
  const headers = new Headers(init?.headers);
  headers.set("X-Madamgy-Request", "1");
  return fetch(input, { ...init, headers, credentials: "include", cache: "no-store" });
}

export const issueFamilyAccess = (id: string) => request<{ token: string; expires_at: string }>(`/api/admin/registrations/${encodeURIComponent(id)}/family-access`, { method: "POST", body: JSON.stringify({ guardian_verified: true }) });
export const redeemFamilyAccess = (child_name: string, date_of_birth: string, token: string, guardian_name: string) => request<{ id: string; token: string }>("/api/family/auth/recover", { method: "POST", body: JSON.stringify({ child_name, date_of_birth, token, guardian_name }) });

export const saveMeeting = (id: string, meeting_url: string, expected: {doctor_id: string; meeting_url: string}) => request<{ok: boolean}>(`/api/appointments/${encodeURIComponent(id)}/meeting`, {method:"PUT", body:JSON.stringify({meeting_url, expected_doctor_id: expected.doctor_id, expected_meeting_url: expected.meeting_url})});
export const getDoctorWallet = () => request<DoctorWalletData>("/api/doctor/wallet");
export const savePayoutDestination = (input: PayoutDestination) => request<{masked_destination:string}>("/api/doctor/wallet/destination", {method:"PUT",body:JSON.stringify(input)});
export const requestWithdrawal = (amount_paise:number,request_key:string) => request<Withdrawal>("/api/doctor/wallet/withdrawals",{method:"POST",body:JSON.stringify({amount_paise,request_key})});
export const cancelWithdrawal = (id:string) => request<{ok:boolean}>(`/api/doctor/wallet/withdrawals/${encodeURIComponent(id)}/cancel`,{method:"POST",body:"{}"});
export const getWallets = () => request<WalletBalance[]>("/api/admin/wallets");
export const getWithdrawals = () => request<Withdrawal[]>("/api/admin/withdrawals");
export const revealWithdrawalDestination = (id:string) => request<PayoutDestination>(`/api/admin/withdrawals/${encodeURIComponent(id)}/destination`,{method:"POST",body:JSON.stringify({manual_transfer_review:true})});
export const decideWithdrawal = (id:string,input:{action:"processing"|"paid"|"rejected";transferred_paise?:number;transfer_reference?:string;transferred_at?:string;transfer_completed?:boolean;note?:string}) => request<{ok:boolean}>(`/api/admin/withdrawals/${encodeURIComponent(id)}/decision`,{method:"POST",body:JSON.stringify(input)});
export const saveDoctorEarning = (doctor_earning_paise:number|null) => request<ConsultationSettings>("/api/admin/earnings",{method:"PUT",body:JSON.stringify({doctor_earning_paise})});

export const getRefundReviews = () => request<RefundReview[]>("/api/admin/refund-reviews");
export const syncRefundReview = (orderID: string) => request<{ok: boolean}>(`/api/admin/refund-reviews/${encodeURIComponent(orderID)}/sync`, {method: "POST", body: "{}"});
export const decideRefund = (refundID: string, input: {adjustment_paise: number; expected_remaining_paise: number; explanation: string; confirmed: boolean}) => request<{ok: boolean}>(`/api/admin/refund-reviews/${encodeURIComponent(refundID)}/decision`, {method: "POST", body: JSON.stringify(input)});

async function itemizedOrder(path: string, init: RequestInit): Promise<CheckoutOrder> {
  try { return await request<CheckoutOrder>(path, init); }
  catch (error) {
    if (error instanceof ApiError && error.status === 404) {
      throw new ApiError(409, "Checkout is being updated. Please refresh and try again shortly. Your saved registration is unchanged.");
    }
    throw error;
  }
}
