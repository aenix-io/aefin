// The REST client of docs/api.md: one small typed function per route. A
// failed request throws ApiError with the server's RFC 7807 problem: the
// stable code, the sentence for people, the current record of a 409 and
// the field problems of a 422.

import { humanError } from "@kit-src/errors";

import type {
  AccessInfo,
  Account,
  AccountMap,
  Allocation,
  Budget,
  BudgetRef,
  Category,
  Chain,
  ChainDetail,
  CloseRow,
  CloseStatus,
  Close,
  Contract,
  Counterparty,
  CrmDeal,
  DimKind,
  DimValue,
  Document,
  Entity,
  Import,
  ImportResult,
  Invoice,
  InvoiceDetail,
  InvoiceRow,
  Lot,
  MatchProposal,
  Meta,
  Pair,
  PairsView,
  Rate,
  Recurring,
  Report,
  ReviewQueue,
  Rule,
  RuleOffer,
  Sniff,
  Split,
  Template,
  Txn,
  TxnDetail,
  TxnList,
  Valuation,
  CsvMapping,
} from "./types";

export interface FieldProblem {
  path: string;
  detail: string;
}

export class ApiError extends Error {
  status: number;
  code: string;
  detail: string;
  /** current: the record as it is now (409 conflict). */
  current?: unknown;
  problems: FieldProblem[];
  /** body: the whole problem, for fields a route adds (import, status). */
  body: Record<string, unknown>;

  constructor(status: number, code: string, detail: string, body: Record<string, unknown> = {}) {
    super(detail || code || `HTTP ${status}`);
    this.status = status;
    this.code = code;
    this.detail = detail;
    this.current = body.current;
    this.problems = Array.isArray(body.problems) ? (body.problems as FieldProblem[]) : [];
    this.body = body;
  }

  /** text: the sentence a person reads. */
  get text(): string {
    if (this.code === "monthClosed") {
      return "This month is closed, so the line cannot change. Add an adjustment instead.";
    }
    if (this.code === "conflict") {
      return "Someone changed this record while you were editing it.";
    }
    return humanError(this.status, this.code, this.detail);
  }
}

/** errorText: what a failed call says to people. */
export function errorText(e: unknown): string {
  if (e instanceof ApiError) {
    return e.text;
  }
  return e instanceof Error ? e.message : String(e);
}

/** WithUndo: every write answers its undo token. */
export type WithUndo<T> = T & { undo: string };

/** fetchImpl is swapped by tests and the fixture mode. */
let fetchImpl: typeof fetch = (...a) => fetch(...a);

export function setFetch(f: typeof fetch): void {
  fetchImpl = f;
}

export function currentFetch(): typeof fetch {
  return fetchImpl;
}

async function parseProblem(res: Response): Promise<ApiError> {
  let body: Record<string, unknown> = {};
  try {
    body = (await res.json()) as Record<string, unknown>;
  } catch {
    // a proxy or a crash answered without JSON
  }
  const code = typeof body.code === "string" ? body.code : res.status === 401 ? "notAuthenticated" : res.status >= 500 ? "internal" : "";
  const detail = typeof body.detail === "string" ? body.detail : "";
  return new ApiError(res.status, code, detail, body);
}

export async function request<T>(method: string, path: string, body?: unknown, init: RequestInit = {}): Promise<T> {
  let res: Response;
  const isForm = typeof FormData !== "undefined" && body instanceof FormData;
  try {
    res = await fetchImpl(path, {
      method,
      credentials: "same-origin",
      headers: body === undefined || isForm ? { Accept: "application/json" } : { "Content-Type": "application/json", Accept: "application/json" },
      body: body === undefined ? undefined : isForm ? (body as FormData) : JSON.stringify(body),
      ...init,
    });
  } catch {
    throw new ApiError(0, "network", "");
  }
  if (!res.ok) {
    throw await parseProblem(res);
  }
  if (res.status === 204) {
    return undefined as T;
  }
  const text = await res.text();
  return (text ? fillLists(JSON.parse(text)) : undefined) as T;
}

/** LIST_KEYS: fields that hold lists. The Go server writes an empty list
 *  as null; fillLists turns those nulls into [] so screens can map them. */
const LIST_KEYS = new Set([
  "items", "counts", "pairs", "proposals", "matches", "allocations", "invoices", "documents", "history", "splits", "txns", "lines", "links",
  "evidence", "source", "values", "categories", "entities", "accounts", "dims", "templates", "rules", "counterparties", "budgets", "closes",
  "account_maps", "balances", "problems", "reopened", "disposals", "parts", "aliases", "docs", "unknown", "added", "principals",
  "bootstrap_admins", "bindings", "admins", "kpis", "tables", "series", "notes", "rows", "columns", "points", "headers",
  "unpaired_intercompany", "broken_files", "emails", "users", "groups", "verbs", "invoices", "amounts",
]);

export function fillLists(v: unknown): unknown {
  if (Array.isArray(v)) {
    for (let i = 0; i < v.length; i++) v[i] = fillLists(v[i]);
    return v;
  }
  if (v && typeof v === "object") {
    const o = v as Record<string, unknown>;
    for (const k of Object.keys(o)) {
      if (o[k] === null && LIST_KEYS.has(k) && k !== "users") o[k] = [];
      else if (o[k] && typeof o[k] === "object") o[k] = fillLists(o[k]);
    }
  }
  return v;
}

/** qs builds a query string from the set values. */
export function qs(params: Record<string, string | number | boolean | undefined | null | string[]>): string {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (v === undefined || v === null || v === "" || v === false) {
      continue;
    }
    p.set(k, Array.isArray(v) ? v.join(",") : String(v));
  }
  const s = p.toString();
  return s ? `?${s}` : "";
}

const enc = encodeURIComponent;
const get = <T>(path: string) => request<T>("GET", path);
const post = <T>(path: string, body?: unknown) => request<T>("POST", path, body ?? {});
const put = <T>(path: string, body: unknown) => request<T>("PUT", path, body);
const del = <T>(path: string) => request<T>("DELETE", path);

function form(fields: Record<string, string | Blob | undefined>): FormData {
  const f = new FormData();
  for (const [k, v] of Object.entries(fields)) {
    if (v !== undefined && v !== "") {
      f.set(k, v);
    }
  }
  return f;
}

export interface TxnQuery {
  entity?: string;
  account?: string;
  month?: string;
  from?: string;
  to?: string;
  status?: string;
  category?: string;
  counterparty?: string;
  q?: string;
  pair?: string;
  chain?: string;
  min?: string;
  max?: string;
  sort?: string;
  limit?: number;
  offset?: number;
  dims?: Record<string, string>;
}

function txnQuery(q: TxnQuery): string {
  const { dims, ...rest } = q;
  const flat: Record<string, string | number | undefined> = { ...rest };
  for (const [k, v] of Object.entries(dims ?? {})) {
    flat[`dim.${k}`] = v;
  }
  return qs(flat);
}

/** normalizeReport: empty lists come from the server as null. */
export function normalizeReport(r: Report): Report {
  return {
    ...r,
    params: r.params ?? {},
    kpis: r.kpis ?? [],
    notes: r.notes ?? [],
    series: (r.series ?? []).map((s) => ({ ...s, points: s.points ?? [] })),
    tables: (r.tables ?? []).map((t) => ({ ...t, columns: t.columns ?? [], rows: (t.rows ?? []).map((row) => ({ ...row, cells: row.cells ?? {} })) })),
  };
}

export const api = {
  // session and reference data
  access: () => get<AccessInfo>("/api/access"),
  meta: () => get<Meta>("/api/meta"),
  status: () => get<{ sync: string; head: string; broken_files: string[]; last_backup: string }>("/api/status"),
  search: (q: string, signal?: AbortSignal) => request<{ txns: Txn[]; counterparties: Counterparty[]; invoices: Invoice[] }>("GET", `/api/search${qs({ q })}`, undefined, { signal }),
  logout: () => request<void>("POST", "/auth/logout"),
  undo: (token: string) => post<{ undo?: string }>("/api/undo", { token }),

  // setup
  saveEntity: (e: Entity, isNew: boolean) => (isNew ? post<WithUndo<{ entity: Entity }>>("/api/entities", e) : put<WithUndo<{ entity: Entity }>>(`/api/entities/${enc(e.id)}`, e)),
  saveAccount: (a: Account, isNew: boolean) => (isNew ? post<WithUndo<{ account: Account }>>("/api/accounts", a) : put<WithUndo<{ account: Account }>>(`/api/accounts/${enc(a.id)}`, a)),
  saveCategories: (categories: Category[], version: string) => put<WithUndo<{ categories: Category[] }>>("/api/categories", { categories, version }),
  saveDim: (d: DimKind) => put<WithUndo<{ dim: DimKind }>>(`/api/dims/${enc(d.id)}`, d),
  addDimValue: (kind: string, v: DimValue) => post<WithUndo<{ value: DimValue }>>(`/api/dims/${enc(kind)}/values`, v),
  counterparties: (q = "") => get<Counterparty[]>(`/api/counterparties${qs({ q })}`),
  saveCounterparty: (c: Counterparty, isNew: boolean) =>
    isNew ? post<WithUndo<{ counterparty: Counterparty }>>("/api/counterparties", c) : put<WithUndo<{ counterparty: Counterparty }>>(`/api/counterparties/${enc(c.id)}`, c),
  mergeCounterparty: (id: string, into: string) => post<WithUndo<{ counterparty: Counterparty; moved: number }>>(`/api/counterparties/${enc(id)}/merge`, { into }),
  saveAccountMap: (m: AccountMap) => put<WithUndo<{ map: AccountMap }>>(`/api/account-maps/${enc(m.entity)}`, m),
  saveTemplate: (t: Template, isNew: boolean) => (isNew ? post<WithUndo<{ template: Template }>>("/api/templates", t) : put<WithUndo<{ template: Template }>>(`/api/templates/${enc(t.id)}`, t)),
  deleteTemplate: (id: string) => del<WithUndo<{ template: Template }>>(`/api/templates/${enc(id)}`),

  // transactions and review
  txns: (q: TxnQuery) => get<TxnList>(`/api/txns${txnQuery(q)}`),
  txn: (id: string) => get<TxnDetail>(`/api/txns/${enc(id)}`),
  putTxn: (id: string, body: { version: string; splits?: Split[]; counterparty_id?: string; note?: string; docs?: string[] }) => put<WithUndo<{ txn: Txn }>>(`/api/txns/${enc(id)}`, body),
  applyTemplate: (id: string, version: string, template: string) => post<WithUndo<{ txn: Txn }>>(`/api/txns/${enc(id)}/template`, { version, template }),
  addTxn: (b: { entity: string; account: string; date: string; amount: string; currency: string; description: string; counterparty_id?: string; splits: Split[]; reason: string }) => post<WithUndo<{ txn: Txn }>>("/api/txns", b),
  confirm: (items: { id: string; version: string; splits?: Split[] }[]) => post<WithUndo<{ txns: Txn[]; rule_offer?: RuleOffer | null }>>("/api/review/confirm", { items }),
  unconfirm: (ids: string[]) => post<WithUndo<{ txns: Txn[] }>>("/api/review/unconfirm", { ids }),
  review: (entity?: string, month?: string) => get<ReviewQueue>(`/api/review${qs({ entity, month })}`),
  suggest: (ids?: string[]) => post<WithUndo<{ changed: number }>>("/api/review/suggest", ids ? { ids } : {}),

  // rules
  saveRule: (r: Rule, isNew: boolean) => (isNew ? post<WithUndo<{ rule: Rule }>>("/api/rules", r) : put<WithUndo<{ rule: Rule }>>(`/api/rules/${enc(r.id)}`, r)),
  deleteRule: (id: string) => del<WithUndo<{ rule: Rule }>>(`/api/rules/${enc(id)}`),
  ruleFromTxn: (txn: string, name?: string) => post<{ rule: Rule; template?: Template | null; would_apply: number }>("/api/rules/from-txn", { txn, name }),
  reorderRule: (id: string, priority: number) => post<WithUndo<{ rules: Rule[] }>>("/api/rules/reorder", { id, priority }),
  testRule: (r: Rule) => post<{ matches: Txn[]; total: number }>("/api/rules/test", r),

  // pairs and chains
  pairs: (entity?: string, month?: string) => get<PairsView>(`/api/pairs${qs({ entity, month })}`),
  pair: (b: { out: string; in: string; kind: string; meaning?: string }) => post<WithUndo<{ pair: Pair }>>("/api/pairs", b),
  unpair: (id: string) => del<{ undo: string }>(`/api/pairs/${enc(id)}`),
  // docs/api.md says Chain[]; the server sends {chain, txns, summary}[]: both are read
  chains: () => get<(Chain | ChainDetail)[]>("/api/chains").then((xs) => (xs ?? []).map((x) => ("chain" in x && x.chain ? x.chain : (x as Chain)))),
  chain: (id: string) => get<ChainDetail>(`/api/chains/${enc(id)}`),
  saveChain: (c: Chain, isNew: boolean) => (isNew ? post<WithUndo<{ chain: Chain }>>("/api/chains", c) : put<WithUndo<{ chain: Chain }>>(`/api/chains/${enc(c.id)}`, c)),
  deleteChain: (id: string) => del<WithUndo<{ chain: Chain }>>(`/api/chains/${enc(id)}`),

  // statements, documents, invoices
  sniff: (file: File) => post<Sniff>("/api/imports/sniff", form({ file })),
  importFile: (file: File, account?: string, format?: string, mapping?: CsvMapping) =>
    post<ImportResult>("/api/imports", form({ file, account, format, mapping: mapping ? JSON.stringify(mapping) : undefined })),
  imports: (account?: string, month?: string) => get<Import[]>(`/api/imports${qs({ account, month })}`),
  deleteImport: (id: string) => del<{ removed: number; undo: string }>(`/api/imports/${enc(id)}`),
  uploadDocument: (file: File, kind: string, link: { entity?: string; link_txn?: string; link_invoice?: string }) =>
    post<WithUndo<{ document: Document }>>("/api/documents", form({ file, kind, ...link })),
  documentURL: (id: string) => `/api/documents/${enc(id)}/file`,
  invoices: (q: { entity?: string; direction?: string; status?: string; customer?: string; q?: string }) => get<InvoiceRow[]>(`/api/invoices${qs(q)}`),
  invoice: (id: string) => get<InvoiceDetail>(`/api/invoices/${enc(id)}`),
  saveInvoice: (inv: Invoice, isNew: boolean) => (isNew ? post<WithUndo<{ invoice: Invoice }>>("/api/invoices", inv) : put<WithUndo<{ invoice: Invoice }>>(`/api/invoices/${enc(inv.id)}`, inv)),
  deleteInvoice: (id: string) => del<WithUndo<{ invoice: Invoice }>>(`/api/invoices/${enc(id)}`),
  uploadInvoice: (file: File, direction?: string) => post<WithUndo<{ invoice: Invoice }>>("/api/invoices/upload", form({ file, direction })),
  invoiceMatches: (id: string) => get<MatchProposal[]>(`/api/invoices/${enc(id)}/matches`),
  allocate: (b: { txn: string; invoice: string; amount: string }) => post<WithUndo<{ allocation: Allocation }>>("/api/allocations", b),
  unallocate: (id: string) => del<{ undo: string }>(`/api/allocations/${enc(id)}`),

  // plan, contracts, recurring
  budget: (id: string) => get<Budget>(`/api/budgets/${enc(id)}`),
  newBudget: (b: { entity: string; year: number; name: string; copy_from?: string }) => post<WithUndo<{ budget: Budget }>>("/api/budgets", b),
  putBudget: (id: string, version: string, lines: Budget["lines"]) => put<WithUndo<{ budget: Budget }>>(`/api/budgets/${enc(id)}`, { version, lines }),
  importBudget: (id: string, csv: string) => post<WithUndo<{ budget: Budget; unknown: string[] }>>(`/api/budgets/${enc(id)}/import`, { csv }),
  activateBudget: (id: string) => post<WithUndo<{ budgets: BudgetRef[] }>>(`/api/budgets/${enc(id)}/activate`),
  contracts: () => get<Contract[]>("/api/contracts"),
  saveContract: (c: Contract, isNew: boolean) => (isNew ? post<WithUndo<{ contract: Contract }>>("/api/contracts", c) : put<WithUndo<{ contract: Contract }>>(`/api/contracts/${enc(c.id)}`, c)),
  deleteContract: (id: string) => del<{ undo: string }>(`/api/contracts/${enc(id)}`),
  crmSync: (deals: CrmDeal[]) => post<WithUndo<{ created: number; updated: number }>>("/api/contracts/crm-sync", { deals }),
  recurring: () => get<Recurring[]>("/api/recurring"),
  saveRecurring: (r: Recurring, isNew: boolean) => (isNew ? post<WithUndo<{ recurring: Recurring }>>("/api/recurring", r) : put<WithUndo<{ recurring: Recurring }>>(`/api/recurring/${enc(r.id)}`, r)),
  deleteRecurring: (id: string) => del<{ undo: string }>(`/api/recurring/${enc(id)}`),
  detectRecurring: () => post<Recurring[] | { items: Recurring[] }>("/api/recurring/detect"),

  // close
  closes: (entity: string) => get<CloseRow[]>(`/api/closes${qs({ entity })}`),
  closeStatus: (entity: string, month: string) => get<CloseStatus>(`/api/closes/${enc(entity)}/${enc(month)}`),
  close: (entity: string, month: string, statement_balances?: Record<string, string>) => post<WithUndo<{ close: Close }>>(`/api/closes/${enc(entity)}/${enc(month)}`, statement_balances ? { statement_balances } : {}),
  reopen: (entity: string, month: string, reason: string) => post<WithUndo<{ close: Close }>>(`/api/closes/${enc(entity)}/${enc(month)}/reopen`, { reason }),

  // rates and crypto
  rates: (q: { base?: string; quote?: string; from?: string; to?: string }) => get<Rate[]>(`/api/rates${qs(q)}`),
  addRate: (r: Rate) => post<WithUndo<{ rate: Rate; reconverted: number }>>("/api/rates", r),
  fetchRates: (source: string, from: string, to: string) => post<WithUndo<{ added: number; reconverted: number }>>("/api/rates/fetch", { source, from, to }),
  lots: (account: string) => get<Lot[]>(`/api/lots${qs({ account })}`),
  valuations: (account: string) => get<Valuation[]>(`/api/valuations${qs({ account })}`),
  addValuation: (b: { account: string; token: string; date: string; price_usd: string }) => post<WithUndo<{ valuation: Valuation }>>("/api/valuations", b),

  // reports
  report: (id: string, q: { entity?: string; from?: string; to?: string; basis?: string; version?: string }) => get<Report>(`/api/reports/${enc(id)}${qs(q)}`).then(normalizeReport),
  reportCSV: (id: string, q: Record<string, string | undefined>) => `/api/reports/${enc(id)}.csv${qs(q)}`,
  investorUpdate: (month: string) => get<{ markdown: string }>(`/api/reports/investor-update${qs({ month })}`),

  // access policy (the platform's routes)
  policy: () => get<unknown>("/api/access/policy"),
  policyReview: () => get<unknown>("/api/access/review"),
  /** savePolicy: PUT the policy; confirm=true answers the 409 that warns
   *  the change takes away someone's access, the saver's own included. */
  savePolicy: (policy: unknown, confirm = false) => request<unknown>("PUT", "/api/access/policy", policy, confirm ? { headers: { "Content-Type": "application/json", Accept: "application/json", "X-Confirm-Access-Loss": "true" } } : {}),
};
