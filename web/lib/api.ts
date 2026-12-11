import { asBool, asText } from "./text";
import type {
  Account,
  ActivityItem,
  AgeingRow,
  AuditReport,
  BankAccount,
  BankTransaction,
  Bill,
  CopilotReply,
  DocumentRecord,
  DraftAction,
  Employee,
  FinancialStatements,
  FixedAsset,
  GSTR1Summary,
  GSTR2BReconcileRow,
  GSTR3BSummary,
  HSNSACCode,
  HabitInsight,
  Invoice,
  ItemService,
  LedgerLine,
  Party,
  PayrollRun,
  PlaybookEntry,
  RecurringSchedule,
  Session,
  TDSSectionSummary,
  TallyResult,
  TenantProfile,
  TrialRow,
} from "./types";

const base = () => process.env.NEXT_PUBLIC_API_URL ?? "http://localhost:8080";

export class ApiError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

type Options = {
  method?: string;
  body?: unknown;
  raw?: string;
  contentType?: string;
  session: Session;
  idempotency?: boolean;
};

async function request<T>(path: string, opts: Options, retry = true): Promise<T> {
  const headers: Record<string, string> = {};
  if (opts.session.accessToken) headers.Authorization = `Bearer ${opts.session.accessToken}`;
  let body: BodyInit | undefined;
  if (opts.raw != null) {
    body = opts.raw;
    headers["Content-Type"] = opts.contentType ?? "application/json";
  } else if (opts.body != null) {
    body = JSON.stringify(opts.body);
    headers["Content-Type"] = "application/json";
  }
  if (opts.idempotency) headers["Idempotency-Key"] = crypto.randomUUID();

  const response = await fetch(`${base()}${path}`, { method: opts.method ?? "GET", headers, body });
  if (response.status === 401 && retry && opts.session.refreshToken && !opts.session.specimen) {
    const rotated = await refresh(opts.session);
    opts.session.accessToken = rotated.accessToken;
    opts.session.refreshToken = rotated.refreshToken;
    persist(opts.session);
    return request<T>(path, opts, false);
  }
  const text = await response.text();
  const payload = text ? (JSON.parse(text) as { error?: string }) : {};
  if (!response.ok) throw new ApiError(response.status, payload.error || response.statusText);
  return payload as T;
}

const storageKey = "finos.session";

export function persist(session: Session | null) {
  if (typeof window === "undefined") return;
  if (!session) localStorage.removeItem(storageKey);
  else localStorage.setItem(storageKey, JSON.stringify(session));
}

export function loadSession(): Session | null {
  if (typeof window === "undefined") return null;
  const raw = localStorage.getItem(storageKey);
  if (!raw) return null;
  try {
    return JSON.parse(raw) as Session;
  } catch {
    return null;
  }
}

export function readClaims(token: string): { role?: string; tid?: string } {
  try {
    const part = token.split(".")[1];
    if (!part) return {};
    const json = JSON.parse(atob(part.replace(/-/g, "+").replace(/_/g, "/"))) as { role?: string; tid?: string };
    return json;
  } catch {
    return {};
  }
}

export async function login(input: { email: string; password: string; tenantId: string; totp: string }): Promise<Session> {
  const response = await fetch(`${base()}/api/v1/auth/login`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      email: input.email,
      password: input.password,
      tenant_id: input.tenantId,
      totp_code: input.totp,
    }),
  });
  const payload = (await response.json()) as { error?: string; access_token?: string; refresh_token?: string; role?: string };
  if (!response.ok) throw new ApiError(response.status, payload.error || "Sign-in failed");
  const session: Session = {
    accessToken: payload.access_token || "",
    refreshToken: payload.refresh_token || "",
    tenantId: input.tenantId,
    role: payload.role || readClaims(payload.access_token || "").role || "",
    email: input.email.trim(),
    specimen: false,
  };
  persist(session);
  return session;
}

export async function registerCompany(input: {
  email: string;
  fullName: string;
  password: string;
  companyName: string;
  entityType: string;
  stateCode: string;
  gstin?: string;
}): Promise<Session> {
  const response = await fetch(`${base()}/api/v1/auth/register`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      email: input.email,
      full_name: input.fullName,
      password: input.password,
      company_name: input.companyName,
      entity_type: input.entityType,
      state_code: input.stateCode,
      gstin: input.gstin || "",
    }),
  });
  const payload = (await response.json()) as {
    error?: string;
    tenant_id?: string;
    access_token?: string;
    refresh_token?: string;
    role?: string;
  };
  if (!response.ok) throw new ApiError(response.status, payload.error || "Registration failed");
  const session: Session = {
    accessToken: payload.access_token || "",
    refreshToken: payload.refresh_token || "",
    tenantId: payload.tenant_id || "",
    role: payload.role || "FOUNDER_ADMIN",
    email: input.email.trim(),
    specimen: false,
  };
  persist(session);
  return session;
}

async function refresh(session: Session): Promise<Session> {
  const response = await fetch(`${base()}/api/v1/auth/refresh`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ tenant_id: session.tenantId, refresh_token: session.refreshToken }),
  });
  const payload = (await response.json()) as { error?: string; access_token?: string; refresh_token?: string };
  if (!response.ok || !payload.access_token || !payload.refresh_token) {
    throw new ApiError(response.status, payload.error || "Session expired");
  }
  session.accessToken = payload.access_token;
  session.refreshToken = payload.refresh_token;
  const claims = readClaims(payload.access_token);
  if (claims.role) session.role = claims.role;
  return session;
}

function cleanParty(raw: Record<string, unknown>): Party {
  return {
    id: String(raw.id ?? ""),
    legal_name: asText(raw.legal_name),
    display_name: asText(raw.display_name),
    party_type: asText(raw.party_type),
    is_foreign: asBool(raw.is_foreign),
    country_code: asText(raw.country_code),
    currency: asText(raw.currency),
    gstin: asText(raw.gstin),
    state_code: asText(raw.state_code),
    is_msme: asBool(raw.is_msme),
    udyam_number: asText(raw.udyam_number),
    email: asText(raw.email),
    phone: asText(raw.phone),
    pan_on_file: Boolean(asText(raw.pan_hash)),
  };
}

export const api = {
  accounts: (session: Session) => request<Account[]>("/api/v1/ledger/accounts", { session }).then((rows) => rows ?? []),
  parties: async (session: Session) => {
    const rows = await request<Record<string, unknown>[]>("/api/v1/ledger/parties", { session });
    return (rows ?? []).map(cleanParty);
  },
  trial: (session: Session, fy: string) =>
    request<TrialRow[]>(`/api/v1/ledger/trial-balance?fy=${encodeURIComponent(fy)}`, { session }).then((rows) => rows ?? []),
  ageing: (session: Session, kind: "AR" | "AP") =>
    request<AgeingRow[]>(`/api/v1/ledger/ageing?kind=${kind}`, { session }).then((rows) => rows ?? []),
  audit: (session: Session, fy: string) => request<AuditReport>(`/api/v1/audit/verify?fy=${encodeURIComponent(fy)}`, { session }),
  ledger: (session: Session, partyId: string) =>
    request<LedgerLine[]>(`/api/v1/ledger/parties/${partyId}/ledger`, { session }).then((rows) => rows ?? []),
  createParty: (session: Session, body: unknown) =>
    request<Record<string, unknown>>("/api/v1/ledger/parties", { method: "POST", body, session, idempotency: true }).then(cleanParty),
  postVoucher: (session: Session, body: unknown) =>
    request<{ id: string; voucher_number: string }>("/api/v1/ledger/vouchers", { method: "POST", body, session, idempotency: true }),
  reverse: (session: Session, id: string, body: unknown) =>
    request<{ voucher_number: string }>(`/api/v1/ledger/vouchers/${id}/reverse`, { method: "POST", body, session, idempotency: true }),
  tally: (session: Session, raw: string, contentType: string) =>
    request<TallyResult>("/api/v1/ledger/tally-import", { method: "POST", raw, contentType, session }),

  documents: (session: Session, fy: string, category = "") =>
    request<DocumentRecord[]>(
      `/api/v1/vault/documents?fy=${encodeURIComponent(fy)}&category=${encodeURIComponent(category)}`,
      { session },
    ).then((rows) => rows ?? []),

  uploadDocument: async (session: Session, formData: FormData): Promise<DocumentRecord> => {
    const response = await fetch(`${base()}/api/v1/vault/documents`, {
      method: "POST",
      headers: session.accessToken ? { Authorization: `Bearer ${session.accessToken}` } : undefined,
      body: formData,
    });
    const text = await response.text();
    const payload = text ? (JSON.parse(text) as { error?: string }) : {};
    if (!response.ok) throw new ApiError(response.status, payload.error || response.statusText);
    return payload as DocumentRecord;
  },

  downloadDocumentBlob: async (session: Session, docId: string): Promise<Blob> => {
    const response = await fetch(`${base()}/api/v1/vault/documents/${docId}/download`, {
      headers: session.accessToken ? { Authorization: `Bearer ${session.accessToken}` } : undefined,
    });
    if (!response.ok) throw new ApiError(response.status, "Could not load document");
    return response.blob();
  },

  items: (session: Session) =>
    request<ItemService[]>("/api/v1/items", { session }).then((rows) => rows ?? []),

  createItem: (session: Session, body: unknown) =>
    request<ItemService>("/api/v1/items", { method: "POST", body, session, idempotency: true }),

  invoices: (session: Session, fy: string) =>
    request<Invoice[]>(`/api/v1/invoices?fy=${encodeURIComponent(fy)}`, { session }).then((rows) => rows ?? []),

  getInvoice: (session: Session, id: string) =>
    request<Invoice>(`/api/v1/invoices/${id}`, { session }),

  createInvoice: (session: Session, body: unknown) =>
    request<Invoice>("/api/v1/invoices", { method: "POST", body, session, idempotency: true }),

  postInvoice: (session: Session, id: string) =>
    request<Invoice>(`/api/v1/invoices/${id}/post`, { method: "POST", body: {}, session, idempotency: true }),

  recordReceipt: (session: Session, id: string, body: unknown) =>
    request<Invoice>(`/api/v1/invoices/${id}/receipt`, { method: "POST", body, session, idempotency: true }),

  bills: (session: Session, fy: string) =>
    request<Bill[]>(`/api/v1/bills?fy=${encodeURIComponent(fy)}`, { session }).then((rows) => rows ?? []),

  createBill: (session: Session, body: unknown) =>
    request<Bill>("/api/v1/bills", { method: "POST", body, session, idempotency: true }),

  postBill: (session: Session, id: string) =>
    request<Bill>(`/api/v1/bills/${id}/post`, { method: "POST", body: {}, session, idempotency: true }),

  recordBillPayment: (session: Session, id: string, body: unknown) =>
    request<Bill>(`/api/v1/bills/${id}/payment`, { method: "POST", body, session, idempotency: true }),

  statements: (session: Session, fy: string) =>
    request<FinancialStatements>(`/api/v1/reports/statements?fy=${encodeURIComponent(fy)}`, { session }),

  activity: (session: Session, table = "") =>
    request<ActivityItem[]>(`/api/v1/activity?table=${encodeURIComponent(table)}`, { session }).then((rows) => rows ?? []),

  bankAccounts: (session: Session) =>
    request<BankAccount[]>("/api/v1/banking/accounts", { session }).then((rows) => rows ?? []),
  createBankAccount: (session: Session, body: unknown) =>
    request<BankAccount>("/api/v1/banking/accounts", { method: "POST", body, session, idempotency: true }),
  bankTransactions: (session: Session, status = "") =>
    request<BankTransaction[]>(`/api/v1/banking/transactions?status=${encodeURIComponent(status)}`, { session }).then((rows) => rows ?? []),
  importBankCSV: (session: Session, bankAccountId: string, raw: string) =>
    request<BankTransaction[]>(`/api/v1/banking/accounts/${bankAccountId}/import-csv`, { method: "POST", raw, contentType: "text/csv", session }),
  reconcileBankTx: (session: Session, txId: string, body: unknown) =>
    request<BankTransaction>(`/api/v1/banking/transactions/${txId}/reconcile`, { method: "POST", body, session, idempotency: true }),

  gstr1: (session: Session, period: string) =>
    request<GSTR1Summary>(`/api/v1/gst/gstr1?period=${encodeURIComponent(period)}`, { session }),
  gstr2b: (session: Session, period: string) =>
    request<GSTR2BReconcileRow[]>(`/api/v1/gst/gstr2b?period=${encodeURIComponent(period)}`, { session }).then((rows) => rows ?? []),
  importGSTR2B: (session: Session, body: unknown) =>
    request<GSTR2BReconcileRow[]>("/api/v1/gst/gstr2b/import", { method: "POST", body, session }),
  gstr3b: (session: Session, period: string) =>
    request<GSTR3BSummary>(`/api/v1/gst/gstr3b?period=${encodeURIComponent(period)}`, { session }),
  fileGST: (session: Session, returnPeriod: string, returnType: "GSTR1" | "GSTR3B") =>
    request<GSTR3BSummary>("/api/v1/gst/file", { method: "POST", body: { return_period: returnPeriod, return_type: returnType }, session, idempotency: true }),

  employees: (session: Session) =>
    request<Employee[]>("/api/v1/payroll/employees", { session }).then((rows) => rows ?? []),
  createEmployee: (session: Session, body: unknown) =>
    request<Employee>("/api/v1/payroll/employees", { method: "POST", body, session, idempotency: true }),
  payrollRuns: (session: Session) =>
    request<PayrollRun[]>("/api/v1/payroll/runs", { session }).then((rows) => rows ?? []),
  runPayroll: (session: Session, payMonth: string, postImmediately: boolean) =>
    request<PayrollRun>("/api/v1/payroll/runs", { method: "POST", body: { pay_month: payMonth, post_immediately: postImmediately }, session, idempotency: true }),
  tdsSummary: (session: Session, fy: string) =>
    request<TDSSectionSummary[]>(`/api/v1/payroll/tds-summary?fy=${encodeURIComponent(fy)}`, { session }).then((rows) => rows ?? []),

  drafts: (session: Session, status = "") =>
    request<DraftAction[]>(`/api/v1/agent/drafts?status=${encodeURIComponent(status)}`, { session }).then((rows) => rows ?? []),
  proposeBillFromDoc: (session: Session, docId: string, hint = "") =>
    request<DraftAction>(`/api/v1/agent/drafts/from-document/${docId}`, { method: "POST", body: { hint }, session }),
  reviewDraft: (session: Session, draftId: string, decision: "APPROVE" | "REJECT") =>
    request<DraftAction>(`/api/v1/agent/drafts/${draftId}/review`, { method: "POST", body: { decision }, session, idempotency: true }),
  insights: (session: Session) =>
    request<HabitInsight[]>("/api/v1/agent/insights", { session }).then((rows) => rows ?? []),
  scanInsights: (session: Session) =>
    request<HabitInsight[]>("/api/v1/agent/insights/scan", { method: "POST", body: {}, session }),
  copilot: (session: Session, message: string, conversationId?: string) =>
    request<CopilotReply>("/api/v1/agent/copilot", { method: "POST", body: { message, conversation_id: conversationId }, session }),

  tenantProfile: (session: Session) => request<TenantProfile>("/api/v1/tenant/profile", { session }),
  updateTenantProfile: (session: Session, body: unknown) =>
    request<TenantProfile>("/api/v1/tenant/profile", { method: "PUT", body, session }),

  generateIRN: (session: Session, invoiceId: string) =>
    request<Invoice>(`/api/v1/invoices/${invoiceId}/irn`, { method: "POST", body: {}, session, idempotency: true }),
  recurringInvoices: (session: Session) =>
    request<RecurringSchedule[]>("/api/v1/invoices/recurring", { session }).then((rows) => rows ?? []),
  createRecurringInvoice: (session: Session, body: unknown) =>
    request<RecurringSchedule>("/api/v1/invoices/recurring", { method: "POST", body, session, idempotency: true }),
  runRecurringInvoices: (session: Session) =>
    request<Invoice[]>("/api/v1/invoices/recurring/run", { method: "POST", body: {}, session, idempotency: true }),

  assets: (session: Session) => request<FixedAsset[]>("/api/v1/assets", { session }).then((rows) => rows ?? []),
  registerAsset: (session: Session, body: unknown) =>
    request<FixedAsset>("/api/v1/assets", { method: "POST", body, session, idempotency: true }),
  runDepreciation: (session: Session) =>
    request<{ assets_updated: number; total_dep_inr: string; voucher_number?: string }>("/api/v1/assets/depreciate", { method: "POST", body: {}, session, idempotency: true }),

  hsnSac: (query: string) =>
    fetch(`${base()}/api/v1/gst/hsn-sac?q=${encodeURIComponent(query)}`).then((r) => r.json() as Promise<HSNSACCode[]>),
  fxRate: (from: string, to = "INR") =>
    fetch(`${base()}/api/v1/fx/rate?from=${encodeURIComponent(from)}&to=${encodeURIComponent(to)}`).then(
      (r) => r.json() as Promise<{ from: string; to: string; rate: string; source: string; fetched_at: string }>,
    ),
  playbook: (session: Session, query: string) =>
    request<PlaybookEntry[]>(`/api/v1/knowledge/playbook?q=${encodeURIComponent(query)}`, { session }).then((rows) => rows ?? []),
  exportTallyXML: async (session: Session, fy: string): Promise<Blob> => {
    const response = await fetch(`${base()}/api/v1/reports/tally-export?fy=${encodeURIComponent(fy)}`, {
      headers: session.accessToken ? { Authorization: `Bearer ${session.accessToken}` } : undefined,
    });
    if (!response.ok) throw new ApiError(response.status, "Could not export Tally XML");
    return response.blob();
  },
  publicInvoice: async (token: string) => {
    const response = await fetch(`${base()}/api/v1/public/invoices/${encodeURIComponent(token)}`);
    const payload = await response.json();
    if (!response.ok) throw new ApiError(response.status, payload.error || "Invoice unavailable");
    return payload as {
      company_name: string;
      company_gstin?: string;
      bank_name?: string;
      bank_account_no?: string;
      bank_ifsc?: string;
      invoice: Invoice;
    };
  },
};
