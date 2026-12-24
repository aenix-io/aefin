// A fetch that answers the aefin API from the invented fixtures, for tests
// and for `npm run dev -- --mode fixtures` (the screens without a backend).
// Reads return the fixtures; writes echo the record with an undo token.

import { setFetch } from "./api";
import * as F from "./fixtures";

type Handler = (m: RegExpMatchArray, body: unknown, q: URLSearchParams) => unknown;

const json = (status: number, body: unknown) => new Response(body === undefined ? null : JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });

const GET: [RegExp, Handler][] = [
  [/^\/api\/access$/, () => F.ACCESS],
  [/^\/api\/meta$/, () => F.META],
  [/^\/api\/status$/, () => ({ sync: "ok", head: "fixture", broken_files: [], last_backup: "", repository: { state: "ok", problems: [], checked_at: "" } })],
  [/^\/api\/search$/, (_m, _b, q) => {
    const s = (q.get("q") ?? "").toLowerCase();
    return { txns: F.TXNS.filter((t) => (t.counterparty ?? "").toLowerCase().includes(s)).slice(0, 5), counterparties: F.COUNTERPARTIES.filter((c) => c.name.toLowerCase().includes(s)), invoices: [] };
  }],
  [/^\/api\/txns$/, (_m, _b, q) => {
    const off = Number(q.get("offset") ?? 0);
    const lim = Number(q.get("limit") ?? 5000);
    return { items: F.TXNS.slice(off, off + lim), total: F.TXNS.length, sum_usd: "0" };
  }],
  [/^\/api\/txns\/([^/]+)$/, (m) => F.txnDetail(decodeURIComponent(m[1]))],
  [/^\/api\/review$/, () => F.REVIEW],
  [/^\/api\/counterparties$/, () => F.COUNTERPARTIES],
  [/^\/api\/pairs$/, () => F.PAIRS],
  [/^\/api\/chains$/, () => [F.CHAIN_DETAIL]],
  [/^\/api\/chains\/([^/]+)$/, () => F.CHAIN_DETAIL],
  [/^\/api\/imports$/, () => F.IMPORTS],
  [/^\/api\/invoices$/, (_m, _b, q) => F.INVOICES.filter((i) => !q.get("direction") || i.direction === q.get("direction"))],
  [/^\/api\/invoices\/([^/]+)\/matches$/, () => []],
  [/^\/api\/invoices\/([^/]+)$/, (m) => F.invoiceDetail(decodeURIComponent(m[1]))],
  [/^\/api\/budgets\/([^/]+)$/, () => F.BUDGET],
  [/^\/api\/contracts$/, () => F.CONTRACTS],
  [/^\/api\/recurring$/, () => F.RECURRING],
  [/^\/api\/closes$/, (_m, _b, q) => F.closeRows(q.get("entity") ?? "")],
  [/^\/api\/closes\/([^/]+)\/([^/]+)$/, (m) => F.closeStatus(decodeURIComponent(m[1]), m[2], m[2] === "2026-09")],
  [/^\/api\/rates$/, () => F.RATES],
  [/^\/api\/lots$/, () => []],
  [/^\/api\/valuations$/, () => []],
  [/^\/api\/reports\/investor-update$/, () => ({ markdown: "# Update for November 2026\n\nRevenue grew to $32,000." })],
  [/^\/api\/reports\/([^/.]+)$/, (m) => F.report(m[1])],
  [/^\/api\/access\/policy$/, () => ({ users: { "demo-admin": { name: "Demo Admin", github: "demo-admin" } }, admins: ["demo-admin"], bindings: [], roles: {} })],
  [/^\/api\/access\/review$/, () => ({ principals: [], bootstrap_admins: [] })],
];

/** echo: what a write answers: the record under its key, and undo. */
function echo(path: string, body: unknown): unknown {
  const key = path.split("/")[2] ?? "record";
  const single: Record<string, string> = { entities: "entity", accounts: "account", counterparties: "counterparty", templates: "template", rules: "rule", chains: "chain", invoices: "invoice", contracts: "contract", recurring: "recurring", budgets: "budget", rates: "rate", valuations: "valuation", dims: "value", txns: "txn", pairs: "pair", allocations: "allocation", closes: "close" };
  if (path === "/api/review/confirm") {
    const items = ((body as { items?: { id: string }[] })?.items ?? []).map((i) => ({ ...(F.TXNS.find((t) => t.id === i.id) ?? F.TXNS[0]), status: "confirmed" }));
    return { txns: items, rule_offer: null, undo: "u_fixture" };
  }
  if (path === "/api/undo") return { undo: "u_redo" };
  if (/^\/api\/txns\/[^/]+/.test(path)) {
    const id = decodeURIComponent(path.split("/")[3]);
    const t = F.TXNS.find((x) => x.id === id) ?? F.TXNS[0];
    return { txn: { ...t, ...(body as object), version: String(Number(t.version) + 1) }, undo: "u_fixture" };
  }
  if (path === "/api/categories") return { categories: (body as { categories: unknown }).categories, undo: "u_fixture" };
  if (path.startsWith("/api/budgets")) return { budget: F.BUDGET, unknown: [], undo: "u_fixture" };
  return { [single[key] ?? key]: body, undo: "u_fixture" };
}

/** fixtureFetch answers one request from the fixtures. */
export const fixtureFetch: typeof fetch = async (input, init) => {
  const url = new URL(typeof input === "string" ? input : input instanceof URL ? input.href : input.url, "http://fixture.local");
  const method = (init?.method ?? "GET").toUpperCase();
  if (method === "GET") {
    for (const [re, h] of GET) {
      const m = url.pathname.match(re);
      if (m) return json(200, h(m, undefined, url.searchParams));
    }
    return json(404, { status: 404, code: "notFound", detail: `No fixture for ${url.pathname}.` });
  }
  let body: unknown;
  if (typeof init?.body === "string") body = JSON.parse(init.body);
  return json(200, echo(url.pathname, body));
};

export function installFixtureFetch(): void {
  setFetch(fixtureFetch);
}
