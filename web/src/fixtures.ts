// Invented data for tests and the fixture mode (npm run dev -- --mode
// fixtures). Every company, person, account number and amount here is made
// up: Northwind, Example GmbH and friends, test IBANs, round amounts.

import type {
  AccessInfo,
  Account,
  Budget,
  Category,
  Chain,
  ChainDetail,
  CloseRow,
  CloseStatus,
  Contract,
  Counterparty,
  DimKind,
  Entity,
  Import,
  InvoiceDetail,
  InvoiceRow,
  Meta,
  PairsView,
  Rate,
  Recurring,
  Report,
  ReviewQueue,
  Rule,
  Template,
  Txn,
  TxnDetail,
} from "./types";

export const TODAY = "2026-12-18";

export const ACCESS: AccessInfo = { login: "demo-admin", name: "Demo Admin", role: "admin", can_write: true, can_admin: true, links: [] };

export const ENTITIES: Entity[] = [
  { id: "nw-inc", name: "Northwind Labs Inc", kind: "corp", country: "US", currency: "USD", rate_source: "fed", chart: "us-gaap", vat_payer: false, reg_id: "00-0000000", vat_id: "", doc_threshold: "1000", history_from: "2026-01", archived: false, version: "1" },
  { id: "nw-sro", name: "Northwind s.r.o.", kind: "sro", country: "CZ", currency: "CZK", rate_source: "cnb", chart: "cz", vat_payer: true, reg_id: "12345678", vat_id: "CZ12345678", doc_threshold: "10000", history_from: "2026-01", archived: false, version: "1" },
  { id: "nw-sole", name: "Jan Example OSVČ", kind: "sole", country: "CZ", currency: "CZK", rate_source: "cnb", chart: "none", vat_payer: false, reg_id: "87654321", vat_id: "", doc_threshold: "0", history_from: "2026-01", archived: false, version: "1" },
];

function acct(id: string, entity: string, name: string, kind: string, currency: string, extra: Partial<Account> = {}): Account {
  return { id, entity, name, kind, currency, bank: "", iban: "", number: "", bic: "", network: "", address: "", holdings: false, opening_date: "2026-01-01", opening: "10000", archived: false, version: "1", ...extra };
}

export const ACCOUNTS: Account[] = [
  acct("inc-usd", "nw-inc", "Example Bank USD", "bank", "USD", { bank: "Example Bank", number: "000123456789", opening: "250000" }),
  acct("sro-czk", "nw-sro", "Testbanka CZK", "bank", "CZK", { bank: "Testbanka", iban: "CZ6508000000192000145399", opening: "1500000" }),
  acct("sro-eur", "nw-sro", "Testbanka EUR", "bank", "EUR", { bank: "Testbanka", iban: "CZ6907100000000000123457", opening: "40000" }),
  acct("sro-usd", "nw-sro", "Testbanka USD", "bank", "USD", { bank: "Testbanka", iban: "CZ4201000000000000123456", opening: "20000" }),
  acct("sro-wallet", "nw-sro", "Team wallet", "wallet", "USDT", { network: "tron", address: "TXexampleexampleexampleexample00", holdings: true, opening: "0" }),
  acct("sole-czk", "nw-sole", "Testbanka personal", "bank", "CZK", { bank: "Testbanka", iban: "CZ5508000000001234567899", opening: "80000" }),
];

const C = (id: string, name: string, parent: string, kind: string, cash = "operating", payroll = false): Category => ({ id, name, parent, kind, cash_class: cash, payroll, archived: false });
export const CATEGORIES: Category[] = [
  C("income", "Income", "", "income"),
  C("subscriptions", "Subscriptions and support", "income", "income"),
  C("services", "Services", "income", "income"),
  C("cogs", "Cost of revenue", "", "cogs"),
  C("customer-hosting", "Hosting for customers", "cogs", "cogs"),
  C("expenses", "Operating expenses", "", "expense"),
  C("payroll", "Payroll", "expenses", "expense", "operating", true),
  C("contractors", "Contractors", "expenses", "expense", "operating", true),
  C("infrastructure", "Infrastructure", "expenses", "expense"),
  C("saas", "Software subscriptions", "expenses", "expense"),
  C("travel", "Travel", "expenses", "expense"),
  C("bank-fees", "Bank fees", "expenses", "expense"),
  C("tax", "Taxes", "", "tax"),
  C("vat", "VAT", "tax", "tax"),
  C("finance", "Financing", "", "finance", "financing"),
  C("equity", "Equity", "finance", "finance", "financing"),
  C("transfers", "Transfers", "", "transfer", "internal"),
  C("internal-transfer", "Between own accounts", "transfers", "transfer", "internal"),
].map((c, i) => ({ ...c, order: i + 1 }));

export const DIMS: DimKind[] = [
  { id: "customer", name: "Customer", values: [{ id: "example-gmbh", name: "Example GmbH" }, { id: "contoso", name: "Contoso Ltd" }], version: "1" },
  { id: "person", name: "Person", values: [{ id: "alex", name: "Alex Sample", team: "platform" }, { id: "kim", name: "Kim Test", team: "platform" }, { id: "lee", name: "Lee Demo", team: "sales" }], version: "1" },
  { id: "team", name: "Team", values: [{ id: "platform", name: "Platform" }, { id: "sales", name: "Sales" }], version: "1" },
  { id: "project", name: "Project", values: [{ id: "atlas", name: "Atlas" }], version: "1" },
  { id: "cost_type", name: "Cost type", values: [{ id: "opex", name: "Operating expense" }, { id: "cogs", name: "Cost of revenue" }], version: "1" },
];

export const COUNTERPARTIES: Counterparty[] = [
  { id: "example-gmbh", name: "Example GmbH", aliases: [], category: "subscriptions", country: "DE", stats: { count: 12, total_usd: "120000", last: "2026-11-28" } },
  { id: "contoso", name: "Contoso Ltd", aliases: [], category: "services", country: "GB", stats: { count: 6, total_usd: "36000", last: "2026-11-15" } },
  { id: "cloudco", name: "CloudCo Hosting", aliases: [], category: "customer-hosting", stats: { count: 12, total_usd: "-24000", last: "2026-11-03" } },
  { id: "softsub", name: "SoftSub Inc", aliases: [], category: "saas", stats: { count: 24, total_usd: "-4800", last: "2026-11-20" } },
  { id: "paymaster", name: "Paymaster OÜ", aliases: [], category: "contractors", stats: { count: 3, total_usd: "-30000", last: "2026-11-25" } },
  { id: "nw-inc", name: "Northwind Labs Inc", aliases: [], related: true, stats: { count: 2, total_usd: "0", last: "2026-11-10" } },
];

export const TEMPLATES: Template[] = [{ id: "team-split", name: "Platform team split", parts: [{ share: "0.5", category: "payroll", dims: { person: "alex" } }, { share: "0.5", category: "payroll", dims: { person: "kim" } }], version: "1" }];

export const RULES: Rule[] = [
  { id: "r-cloudco", name: "CloudCo is hosting", priority: 10, enabled: true, when: { counterparty: "CloudCo" }, then: { category: "customer-hosting" }, version: "1" },
  { id: "r-softsub", name: "SoftSub is software", priority: 20, enabled: true, when: { counterparty: "SoftSub", direction: "out" }, then: { category: "saas" }, version: "1" },
];

export const BUDGET: Budget = {
  id: "b-sro-2026",
  entity: "nw-sro",
  year: 2026,
  name: "approved",
  active: true,
  version: "1",
  lines: Array.from({ length: 12 }, (_, i) => {
    const m = `2026-${String(i + 1).padStart(2, "0")}`;
    return [
      { category: "subscriptions", month: m, amount: "200000" },
      { category: "payroll", month: m, amount: "-150000" },
      { category: "saas", month: m, amount: "-5000" },
    ];
  }).flat(),
};

export const META: Meta = {
  settings: { reporting_currency: "USD", history_from: "2026-01", runway_months: 3, large: "5000" },
  entities: ENTITIES,
  accounts: ACCOUNTS,
  categories: CATEGORIES,
  dims: DIMS,
  templates: TEMPLATES,
  rules: RULES,
  counterparties: COUNTERPARTIES,
  budgets: [{ id: BUDGET.id, entity: BUDGET.entity, year: 2026, name: "approved", active: true }],
  closes: [{ entity: "nw-sro", month: "2026-10", by: "demo-admin", at: "2026-11-05T10:00:00Z", balances: [] }],
  account_maps: [],
  version: "1",
};

const RATE: Record<string, string> = { USD: "1", CZK: "0.045", EUR: "1.08", USDT: "1" };
const ENT_RATE: Record<string, Record<string, string>> = { USD: { USD: "1", CZK: "0.045", EUR: "1.08", USDT: "1" }, CZK: { CZK: "1", USD: "22", EUR: "24", USDT: "22" } };

/** txn: one invented line, with USD and entity amounts at round rates. */
export function txn(i: number, p: Partial<Txn> = {}): Txn {
  const account = p.account ?? ACCOUNTS[i % 4].id;
  const a = ACCOUNTS.find((x) => x.id === account) as Account;
  const ent = ENTITIES.find((e) => e.id === a.entity) as Entity;
  const amount = p.amount ?? String((i % 7 === 0 ? 1 : -1) * (100 + (i % 50) * 10));
  const cp = COUNTERPARTIES[i % 5];
  const day = String((i % 27) + 1).padStart(2, "0");
  const month = String((i % 11) + 1).padStart(2, "0");
  const usdRate = RATE[a.currency] ?? "1";
  const entRate = ENT_RATE[ent.currency]?.[a.currency] ?? "1";
  const mul = (x: string, r: string) => (Math.round(Number(x) * Number(r) * 100) / 100).toFixed(2);
  return {
    id: `t${i}`,
    entity: a.entity,
    account,
    date: `2026-${month}-${day}`,
    amount,
    currency: a.currency,
    entity_amount: mul(amount, entRate),
    usd_amount: mul(amount, usdRate),
    fx: { entity_rate: entRate, usd_rate: usdRate, source: ent.rate_source, date: `2026-${month}-${day}` },
    counterparty: cp.name,
    counterparty_id: cp.id,
    description: `Invoice ${1000 + i}`,
    splits: i % 3 === 0 ? [] : [{ amount, category: cp.category ?? "" }],
    status: i % 3 === 0 ? "new" : i % 3 === 1 ? "suggested" : "confirmed",
    suggestion: i % 3 === 1 ? { source: "rule", rule: "r-cloudco", confidence: 0.92, why: "CloudCo is hosting" } : undefined,
    version: "1",
    ...p,
  };
}

/** manyTxns: n invented lines for the performance test. */
export function manyTxns(n: number): Txn[] {
  return Array.from({ length: n }, (_, i) => txn(i));
}

export const TXNS: Txn[] = manyTxns(60);

export function txnDetail(id: string): TxnDetail {
  const t = TXNS.find((x) => x.id === id) ?? TXNS[0];
  return {
    txn: t,
    account: ACCOUNTS.find((a) => a.id === t.account) as Account,
    counterparty: COUNTERPARTIES.find((c) => c.id === t.counterparty_id) ?? null,
    pair: null,
    chain: null,
    allocations: [],
    invoices: [],
    documents: [],
    history: [{ actor: "demo-admin", at: "2026-11-30T09:00:00Z", summary: "Imported from Testbanka" }],
    proposals: { pairs: [], matches: [] },
    locked: t.date < "2026-11",
  };
}

export const REVIEW: ReviewQueue = {
  items: TXNS.filter((t) => t.status !== "confirmed"),
  counts: ENTITIES.map((e) => ({ entity: e.id, month: "2026-11", count: TXNS.filter((t) => t.entity === e.id && t.status !== "confirmed").length })),
  pairs: [],
};

export const INVOICES: InvoiceRow[] = [
  { id: "inv-1", entity: "nw-sro", direction: "issued", number: "2026-0041", counterparty: "example-gmbh", customer_name: "Example GmbH", issue_date: "2026-10-01", due_date: "2026-10-15", currency: "EUR", total: "12000", vat_total: "0", lines: [{ description: "Support, October", amount: "12000", service_from: "2026-10-01", service_to: "2026-10-31", recurring: true }], status: "open", version: "1", state: { status: "overdue", paid: "0", outstanding: "12000", days_overdue: 64 } },
  { id: "inv-2", entity: "nw-sro", direction: "issued", number: "2026-0042", counterparty: "contoso", customer_name: "Contoso Ltd", issue_date: "2026-11-01", due_date: "2026-11-15", currency: "EUR", total: "6000", lines: [{ description: "Consulting", amount: "6000" }], status: "open", version: "1", state: { status: "paid", paid: "6000", outstanding: "0", days_overdue: 0, paid_date: "2026-11-20" } },
  { id: "inv-3", entity: "nw-inc", direction: "issued", number: "INC-7", counterparty: "contoso", customer_name: "Contoso Ltd", issue_date: "2026-12-01", due_date: "2026-12-31", currency: "USD", total: "9000", lines: [{ description: "Subscription, December", amount: "9000", recurring: true }], status: "open", version: "1", state: { status: "open", paid: "0", outstanding: "9000", days_overdue: 0 } },
];

export function invoiceDetail(id: string): InvoiceDetail {
  const r = INVOICES.find((x) => x.id === id) ?? INVOICES[0];
  const { state, customer_name, ...invoice } = r;
  return { invoice, state, customer_name, allocations: [], txns: [], document: null };
}

export const CHAIN: Chain = {
  id: "ch-1",
  name: "November salaries via Paymaster",
  source: ["t5"],
  intermediary: "paymaster",
  links: [
    { person: "alex", amount: "5000", currency: "USDT", usd_amount: "5000", date: "2026-11-26", purpose: "Salary for November", category: "payroll", evidence: [{ kind: "tx_hash", network: "tron", value: "0000aaaa1111bbbb2222cccc3333dddd" }] },
    { person: "kim", amount: "4800", currency: "USDT", usd_amount: "4800", date: "2026-11-26", purpose: "Salary for November", category: "payroll", evidence: [] },
  ],
  version: "1",
};
export const CHAIN_DETAIL: ChainDetail = { chain: CHAIN, txns: [TXNS[5]], summary: { source_usd: "10000", delivered_usd: "9800", kept_usd: "200" } };

export const PAIRS: PairsView = {
  pairs: [{ id: "p-1", kind: "transfer", out: "t1", in: "t2", fee: "5", fx_diff: "0" }],
  proposals: [{ out: "t3", in: "t4", kind: "fx", score: 0.95, reason: "Same day, amounts match at the bank's rate" }],
  unpaired_intercompany: [TXNS[8]],
};

export function closeStatus(entity: string, month: string, ready: boolean): CloseStatus {
  return {
    entity,
    month,
    ready,
    unconfirmed: ready ? 0 : 4,
    problems: ready
      ? []
      : [
          { kind: "unconfirmed", detail: "4 lines are not confirmed.", blocking: true },
          { kind: "no_statement", account: "sro-wallet", detail: "Team wallet has no statement for the month.", blocking: true },
        ],
    balances: [{ account: "sro-czk", currency: "CZK", statement: "1500000", computed: "1500000", entity_amount: "1500000", usd: "67500" }],
  };
}

export function closeRows(entity: string): CloseRow[] {
  return ["2026-09", "2026-10", "2026-11", "2026-12"].map((m) => ({ entity, month: m, closed: entity === "nw-sro" && m <= "2026-10", status: closeStatus(entity, m, m === "2026-09") }));
}

export const IMPORTS: Import[] = [
  { id: "imp-1", account: "sro-czk", entity: "nw-sro", format: "camt053", parser: "camt053", file_name: "testbanka-2026-11.xml", file_sha: "x", doc: "", from: "2026-11-01", to: "2026-11-30", currency: "CZK", has_balances: true, opening: "1400000", closing: "1500000", movements: "100000", status: "accepted", problem: "", rows: 40, added: 38, duplicates: 2, by: "demo-admin", at: "2026-12-02T08:00:00Z" },
];

export const RATES: Rate[] = [
  { date: "2026-11-30", base: "USD", quote: "CZK", rate: "22.000", source: "cnb" },
  { date: "2026-11-30", base: "EUR", quote: "CZK", rate: "24.000", source: "cnb" },
];

export const CONTRACTS: Contract[] = [{ id: "c-1", entity: "nw-sro", customer: "example-gmbh", name: "Support for Example GmbH", currency: "EUR", monthly_value: "12000", start: "2026-01", billing: "monthly", probability: "1", version: "1" }];
export const RECURRING: Recurring[] = [{ id: "rc-1", entity: "nw-sro", name: "Office rent", category: "expenses", amount: "-30000", currency: "CZK", every: "month", day: 5, start: "2026-01", version: "1" }];

const MONTHS = Array.from({ length: 12 }, (_, i) => `2026-${String(i + 1).padStart(2, "0")}`);

/** report: a generic invented report with KPIs, a signed chart and a table
 *  with a total and a drill-down. */
export function report(id: string): Report {
  return {
    id,
    title: id === "home" ? "Finance" : id,
    params: { as_of: TODAY },
    currency: "USD",
    kpis: [
      { id: "cash", label: "Cash", value: "412000", unit: "money", drill: "/setup/accounts" },
      { id: "burn", label: "Net burn", value: "-18000", unit: "money", tone: "bad", delta: "-0.05" },
      { id: "runway", label: "Runway", value: "22.9", unit: "months", tone: "good" },
    ],
    series: [
      { id: "cash", label: "Cash", kind: "line", points: MONTHS.map((x, i) => ({ x, y: String(300000 + i * 10000) })) },
      { id: "net", label: "Net burn", kind: "bar", points: MONTHS.map((x, i) => ({ x, y: String(i % 3 === 0 ? 4000 : -18000) })) },
    ],
    tables: [
      {
        id: "pnl",
        title: "Profit and loss",
        columns: [{ key: "name", label: "Category", kind: "text" }, ...MONTHS.slice(9).map((m) => ({ key: m, label: m, kind: "money" })), { key: "total", label: "Total", kind: "money" }],
        rows: [
          { key: "income", cells: { name: { t: "Income" }, "2026-10": { n: "30000" }, "2026-11": { n: "32000" }, "2026-12": { n: "15000" }, total: { n: "77000" } }, drill: "category=income&from=2026-10&to=2026-12" },
          { key: "expenses", cells: { name: { t: "Operating expenses" }, "2026-10": { n: "-40000" }, "2026-11": { n: "-41000" }, "2026-12": { n: "-20000" }, total: { n: "-101000" } } },
          { key: "net", kind: "total", cells: { name: { t: "Net result" }, "2026-10": { n: "-10000" }, "2026-11": { n: "-9000" }, "2026-12": { n: "-5000" }, total: { n: "-24000" } } },
        ],
      },
    ],
    notes: [],
  };
}
