// The JSON shapes of aefin's records (pkg/fin/model.go), reports
// (pkg/report/types.go) and the API answers of docs/api.md. Amounts are
// decimal strings ("-1234.5"): never parse them into floats for arithmetic,
// use dec.ts.

export type Dec = string;
export type Dims = Record<string, string>;

export type Role = "admin" | "editor" | "viewer" | "reviewer" | "";

export interface Entity {
  id: string;
  name: string;
  kind: string;
  country: string;
  currency: string;
  rate_source: string;
  chart: string;
  vat_payer: boolean;
  reg_id: string;
  vat_id: string;
  tax_regime?: Record<string, string>;
  doc_threshold: Dec;
  history_from: string;
  archived: boolean;
  version?: string;
}

export interface Account {
  id: string;
  entity: string;
  name: string;
  kind: string;
  currency: string;
  bank: string;
  iban: string;
  number: string;
  bic: string;
  network: string;
  address: string;
  holdings: boolean;
  opening_date: string;
  opening: Dec;
  archived: boolean;
  version?: string;
}

export interface Import {
  id: string;
  account: string;
  entity: string;
  format: string;
  parser: string;
  file_name: string;
  file_sha: string;
  doc: string;
  from: string;
  to: string;
  currency: string;
  has_balances: boolean;
  opening: Dec;
  closing: Dec;
  movements: Dec;
  status: string;
  problem: string;
  rows: number;
  added: number;
  duplicates: number;
  by: string;
  at: string;
}

export type TxnStatus = "new" | "suggested" | "confirmed";

export interface FX {
  entity_rate: Dec;
  usd_rate: Dec;
  source: string;
  date: string;
}

export interface VAT {
  rate: Dec;
  amount: Dec;
  reverse_charge: boolean;
  tax_date: string;
}

export interface Split {
  amount: Dec;
  share?: Dec;
  category: string;
  dims?: Dims;
  cash_class?: string;
  account?: string;
  vat?: VAT;
  service_from?: string;
  service_to?: string;
  memo?: string;
}

export interface Suggestion {
  source: string;
  rule?: string;
  from_txn?: string;
  template?: string;
  confidence: number;
  by?: string;
  why?: string;
}

export interface Txn {
  id: string;
  entity: string;
  account: string;
  import?: string;
  date: string;
  value_date?: string;
  amount: Dec;
  currency: string;
  orig_amount?: Dec;
  orig_currency?: string;
  entity_amount: Dec;
  usd_amount: Dec;
  fx: FX;
  bank_id?: string;
  reference?: string;
  fingerprint?: string;
  vs?: string;
  ks?: string;
  ss?: string;
  counterparty?: string;
  counterparty_account?: string;
  counterparty_id?: string;
  description?: string;
  tx_hash?: string;
  raw?: Record<string, string>;
  splits: Split[];
  status: TxnStatus;
  suggestion?: Suggestion;
  pair?: string;
  chain?: string;
  docs?: string[];
  note?: string;
  adjustment?: boolean;
  reason?: string;
  confirmed_by?: string;
  confirmed_at?: string;
  version: string;
}

export interface Counterparty {
  id: string;
  name: string;
  aliases: string[];
  accounts?: string[];
  reg_id?: string;
  vat_id?: string;
  country?: string;
  category?: string;
  dims?: Dims;
  is_1099?: boolean;
  w8ben?: boolean;
  related?: boolean;
  crm_company?: string;
  person?: string;
  note?: string;
  version?: string;
  stats?: { count: number; total_usd: Dec; last: string };
}

export interface InvoiceLine {
  description: string;
  amount: Dec;
  vat_rate?: Dec;
  vat?: Dec;
  category?: string;
  dims?: Dims;
  service_from?: string;
  service_to?: string;
  recurring?: boolean;
}

export interface Invoice {
  id: string;
  entity: string;
  direction: "issued" | "received";
  number: string;
  counterparty: string;
  customer?: string;
  issue_date: string;
  due_date: string;
  tax_date?: string;
  currency: string;
  total: Dec;
  vat_total?: Dec;
  vs?: string;
  lines: InvoiceLine[];
  status: string;
  doc?: string;
  source?: string;
  note?: string;
  by?: string;
  at?: string;
  version?: string;
}

export interface InvoiceState {
  status: string;
  paid: Dec;
  outstanding: Dec;
  days_overdue: number;
  paid_date?: string;
}

/** customer_name: who the invoice is with: the counterparty, or the customer
 *  (named after its CRM company). */
export type InvoiceRow = Invoice & { state: InvoiceState; customer_name: string };

export interface Allocation {
  id: string;
  txn: string;
  invoice: string;
  amount: Dec;
  payment_amount: Dec;
  fx_diff?: Dec;
  fee?: Dec;
  by?: string;
  at?: string;
}

export interface Pair {
  id: string;
  kind: string;
  out: string;
  in: string;
  meaning?: string;
  fee?: Dec;
  fx_diff?: Dec;
  rate?: Dec;
  by?: string;
  at?: string;
}

export interface Evidence {
  kind: string;
  value?: string;
  network?: string;
  doc?: string;
}

export interface ChainLink {
  person: string;
  team?: string;
  amount: Dec;
  currency: string;
  usd_amount: Dec;
  date: string;
  purpose?: string;
  category?: string;
  evidence: Evidence[];
}

export interface Chain {
  id: string;
  name: string;
  source: string[];
  intermediary?: string;
  links: ChainLink[];
  note?: string;
  by?: string;
  at?: string;
  version?: string;
}

export interface Condition {
  entity?: string;
  account?: string;
  counterparty?: string;
  counterparty_id?: string;
  counterparty_account?: string;
  description?: string;
  description_regex?: string;
  currency?: string;
  direction?: "" | "in" | "out";
  amount_min?: Dec | null;
  amount_max?: Dec | null;
}

export interface Action {
  category?: string;
  dims?: Dims;
  cash_class?: string;
  template?: string;
  counterparty_id?: string;
}

export interface Rule {
  id: string;
  name: string;
  priority: number;
  enabled: boolean;
  when: Condition;
  then: Action;
  from_txn?: string;
  by?: string;
  at?: string;
  version?: string;
}

export interface TemplatePart {
  share?: Dec;
  amount?: Dec | null;
  category: string;
  dims?: Dims;
  cash_class?: string;
  memo?: string;
}

export interface Template {
  id: string;
  name: string;
  parts: TemplatePart[];
  version?: string;
}

export interface Category {
  id: string;
  name: string;
  parent?: string;
  kind: string;
  cash_class?: string;
  payroll?: boolean;
  order?: number;
  archived?: boolean;
}

export interface DimValue {
  id: string;
  name: string;
  crm_company?: string;
  crm_deal?: string;
  team?: string;
  archived?: boolean;
}

export interface DimKind {
  id: string;
  name: string;
  values: DimValue[];
  version?: string;
}

export interface LedgerAccount {
  code: string;
  name: string;
}

export interface AccountMap {
  entity: string;
  chart: string;
  accounts: LedgerAccount[];
  map: Record<string, string>;
  bank?: Record<string, string>;
  version?: string;
}

export interface BudgetLine {
  category: string;
  month: string;
  amount: Dec;
}

export interface Budget {
  id: string;
  entity: string;
  year: number;
  name: string;
  active: boolean;
  lines: BudgetLine[];
  version?: string;
}

export interface BudgetRef {
  id: string;
  entity: string;
  year: number;
  name: string;
  active: boolean;
}

export interface Rate {
  date: string;
  base: string;
  quote: string;
  rate: Dec;
  source: string;
}

export interface Document {
  id: string;
  kind: string;
  file_name: string;
  sha: string;
  size: number;
  mime: string;
  entity?: string;
  by: string;
  at: string;
}

export interface Contract {
  id: string;
  entity: string;
  customer: string;
  name: string;
  currency: string;
  monthly_value: Dec;
  one_time?: Dec;
  start: string;
  end?: string;
  billing: string;
  payment_days?: number;
  crm_deal?: string;
  crm_company?: string;
  probability: Dec;
  version?: string;
}

export interface Recurring {
  id: string;
  entity: string;
  name: string;
  category: string;
  dims?: Dims;
  amount: Dec;
  currency: string;
  every: string;
  day: number;
  start: string;
  end?: string;
  version?: string;
}

export interface AccountBalance {
  account: string;
  currency: string;
  statement: Dec;
  computed: Dec;
  entity_amount: Dec;
  usd: Dec;
}

export interface Reopen {
  by: string;
  at: string;
  reason: string;
}

export interface Close {
  entity: string;
  month: string;
  by: string;
  at: string;
  balances: AccountBalance[];
  reopened?: Reopen[];
  open?: boolean;
}

export interface CloseProblem {
  kind: "unconfirmed" | "balance_mismatch" | "no_statement" | "previous_open" | "before_history" | "missing_document" | string;
  account?: string;
  txn?: string;
  detail: string;
  blocking: boolean;
}

export interface CloseStatus {
  entity: string;
  month: string;
  ready: boolean;
  unconfirmed: number;
  problems: CloseProblem[];
  balances: AccountBalance[];
}

export interface CloseRow {
  entity: string;
  month: string;
  closed: boolean;
  status: CloseStatus;
}

export interface Disposal {
  date: string;
  qty: Dec;
  cost_usd: Dec;
  proceeds_usd: Dec;
  gain_usd: Dec;
  txn?: string;
}

export interface Lot {
  id: string;
  account: string;
  token: string;
  acquired: string;
  qty: Dec;
  cost_usd: Dec;
  remaining: Dec;
  source_txn?: string;
  disposals: Disposal[];
}

export interface Valuation {
  id: string;
  account: string;
  token: string;
  date: string;
  qty: Dec;
  price_usd: Dec;
  fair_usd: Dec;
  carrying_usd: Dec;
  gain_usd: Dec;
  price_source: string;
  by: string;
  at: string;
}

export interface Settings {
  reporting_currency: string;
  history_from: string;
  runway_months: number;
  large: Dec;
}

// ---- reports ----

export type Unit = "money" | "months" | "pct" | "count" | "days" | "ratio";

export interface KPI {
  id: string;
  label: string;
  value: Dec;
  unit: Unit | string;
  /** currency overrides the report's for a money KPI (the USD figure next
   *  to an entity's own). */
  currency?: string;
  hint?: string;
  tone?: "good" | "bad" | "warn" | "";
  delta?: Dec | null;
  drill?: string;
  missing?: string;
}

export type ColKind = "text" | "money" | "pct" | "int" | "date" | "months";

export interface Column {
  key: string;
  label: string;
  kind: ColKind | string;
  currency?: string;
}

export interface Cell {
  t?: string;
  n?: Dec | null;
}

export interface Row {
  key: string;
  level?: number;
  kind?: "subtotal" | "total" | "";
  cells: Record<string, Cell>;
  drill?: string;
}

export interface Table {
  id: string;
  title: string;
  columns: Column[];
  rows: Row[];
}

export interface Point {
  x: string;
  y: Dec;
}

export interface Series {
  id: string;
  label: string;
  kind: "line" | "bar" | "area" | string;
  points: Point[];
}

export interface Report {
  id: string;
  title: string;
  params: Record<string, string>;
  currency: string;
  kpis: KPI[];
  tables: Table[];
  series: Series[];
  notes: string[];
}

// ---- API answers ----

export interface AccessLink {
  id: string;
  label: string;
  url: string;
  icon?: string;
  access?: string;
}

export interface AccessInfo {
  login: string;
  name: string;
  role: Role;
  can_write: boolean;
  can_admin: boolean;
  links: AccessLink[];
}

export interface Meta {
  settings: Settings;
  entities: Entity[];
  accounts: Account[];
  categories: Category[];
  dims: DimKind[];
  templates: Template[];
  rules: Rule[];
  counterparties: Counterparty[];
  budgets: BudgetRef[];
  closes: Close[];
  /** account_maps: the accountant mappings, when the server includes them. */
  account_maps?: AccountMap[];
  version: string;
}

export interface PairProposal {
  out: string;
  in: string;
  kind: string;
  meaning?: string;
  score: number;
  reason: string;
}

export interface MatchProposal {
  txn: string;
  invoices: string[];
  amounts: Dec[];
  score: number;
  reason: string;
}

export interface TxnList {
  items: Txn[];
  total: number;
  sum_usd: Dec;
}

export interface HistoryItem {
  actor: string;
  at: string;
  summary: string;
}

export interface TxnDetail {
  txn: Txn;
  account: Account;
  counterparty?: Counterparty | null;
  pair?: Pair | null;
  chain?: Chain | null;
  allocations: Allocation[];
  invoices: Invoice[];
  documents: Document[];
  history: HistoryItem[];
  proposals: { pairs: PairProposal[]; matches: MatchProposal[] };
  locked: boolean;
}

export interface ReviewQueue {
  items: Txn[];
  counts: { entity: string; month: string; count: number }[];
  pairs: PairProposal[];
}

export interface RuleOffer {
  txn: string;
  rule: Rule;
  template?: Template | null;
  would_apply: number;
}

export interface Sniff {
  format: string;
  account_guess?: string;
  accounts: string[];
  mapping?: CsvMapping;
  headers?: string[];
  rows?: string[][];
  from?: string;
  to?: string;
  count?: number;
  currency?: string;
  /** problem: why the file cannot be imported here (a PDF, an invoice). */
  problem?: string;
}

/** CsvMapping: which column of a CSV statement holds each field, by header
 *  name or by 0-based index written as a string, and how its dates and
 *  numbers are written (empty means sniffed). */
export interface CsvMapping {
  delimiter?: string;
  decimal?: string;
  date_format?: string;
  skip_rows?: number;
  date?: string;
  value_date?: string;
  amount?: string;
  credit?: string;
  debit?: string;
  currency?: string;
  counterparty?: string;
  counterparty_account?: string;
  description?: string;
  reference?: string;
  bank_id?: string;
  vs?: string;
  balance?: string;
  encoding?: string;
}

export interface ImportResult {
  import: Import;
  added: Txn[];
  duplicates: number;
  undo: string;
}

export interface ChainDetail {
  chain: Chain;
  txns: Txn[];
  summary: { source_usd: Dec; delivered_usd: Dec; kept_usd: Dec };
}

export interface InvoiceDetail {
  invoice: Invoice;
  state: InvoiceState;
  customer_name: string;
  allocations: Allocation[];
  txns: Txn[];
  document?: Document | null;
}

export interface PairsView {
  pairs: Pair[];
  proposals: PairProposal[];
  unpaired_intercompany: Txn[];
}

export interface CrmDeal {
  id: string;
  title: string;
  company_id: string;
  company_name: string;
  value: number;
  currency: string;
  won_at: string;
  expected_close?: string;
  probability: number;
  recurring_monthly?: number;
}
