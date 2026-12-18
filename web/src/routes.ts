// The URL is the state: the screen, the open record, the filters and the
// global entity live in the path and the query, so a pasted link opens
// what the sender saw and Back works.

export type Tab = "home" | "review" | "txns" | "invoices" | "reports" | "plan" | "close" | "setup";

export const SETUP_SECTIONS = [
  "entities",
  "accounts",
  "categories",
  "dims",
  "counterparties",
  "rules",
  "templates",
  "maps",
  "rates",
  "crypto",
  "contracts",
  "recurring",
  "imports",
  "access",
] as const;
export type SetupSection = (typeof SETUP_SECTIONS)[number];

export interface Route {
  tab: Tab;
  /** id: the record of the path (/txns/{id}, /invoices/{id},
   *  /reports/{id}, /plan/{budget}, /setup/{section}). */
  id?: string;
  /** month: the month of /close/{entity}/{month} (id is the entity). */
  month?: string;
  query: Record<string, string>;
  /** unknown: the path matched no screen. */
  unknown?: boolean;
}

function queryOf(search: string): Record<string, string> {
  const q: Record<string, string> = {};
  new URLSearchParams(search).forEach((v, k) => {
    q[k] = v;
  });
  return q;
}

/** parseRoute reads a path and query string. */
export function parseRoute(pathname: string, search = ""): Route {
  const parts = pathname.split("/").filter(Boolean).map(decodeURIComponent);
  const query = queryOf(search);
  const head = parts[0] ?? "";
  switch (head) {
    case "":
      return { tab: "home", query };
    case "review":
      return { tab: "review", query };
    case "txns":
      return { tab: "txns", id: parts[1], query };
    case "invoices":
      return { tab: "invoices", id: parts[1], query };
    case "reports":
      return { tab: "reports", id: parts[1] ?? "monthly", query };
    case "plan":
      return { tab: "plan", id: parts[1], query };
    case "close":
      return { tab: "close", id: parts[1], month: parts[2], query };
    case "setup": {
      const id = parts[1] && (SETUP_SECTIONS as readonly string[]).includes(parts[1]) ? parts[1] : parts[1] ? undefined : "entities";
      return id ? { tab: "setup", id, query } : { tab: "setup", id: "entities", query, unknown: true };
    }
    default:
      return { tab: "home", query, unknown: true };
  }
}

/** href builds a path with a query from the set values (sorted keys, so a
 *  link is stable). */
export function href(path: string, query: Record<string, string | undefined | null> = {}): string {
  const p = new URLSearchParams();
  for (const k of Object.keys(query).sort()) {
    const v = query[k];
    if (v !== undefined && v !== null && v !== "") {
      p.set(k, v);
    }
  }
  const s = p.toString();
  return s ? `${path}?${s}` : path;
}

/** routeHref writes a route back as a URL. */
export function routeHref(r: Route): string {
  const enc = encodeURIComponent;
  let path = "/";
  switch (r.tab) {
    case "home":
      path = "/";
      break;
    case "review":
      path = "/review";
      break;
    case "txns":
      path = r.id ? `/txns/${enc(r.id)}` : "/txns";
      break;
    case "invoices":
      path = r.id ? `/invoices/${enc(r.id)}` : "/invoices";
      break;
    case "reports":
      path = `/reports/${enc(r.id ?? "monthly")}`;
      break;
    case "plan":
      path = r.id ? `/plan/${enc(r.id)}` : "/plan";
      break;
    case "close":
      path = r.id && r.month ? `/close/${enc(r.id)}/${enc(r.month)}` : r.id ? `/close/${enc(r.id)}` : "/close";
      break;
    case "setup":
      path = `/setup/${enc(r.id ?? "entities")}`;
      break;
  }
  return href(path, r.query);
}

/** withEntity keeps the global entity in a link. */
export function withEntity(path: string, entity: string, extra: Record<string, string | undefined> = {}): string {
  return href(path, { entity: entity || undefined, ...extra });
}

// ---- the transactions filter ----

export type TxnView = "lines" | "chains" | "transfers";

export interface TxnFilter {
  view: TxnView;
  accounts: string[];
  /** from, to: months "YYYY-MM", inclusive. */
  from: string;
  to: string;
  /** status: "" all, "unconfirmed", or a comma list of statuses. */
  status: string;
  categories: string[];
  counterparty: string;
  min: string;
  max: string;
  q: string;
  dims: Record<string, string>;
  /** chain: the open chain of the Chains view. */
  chain: string;
  /** cashClass: operating, investing, financing or internal (a cash-flow
   *  drill-down). */
  cashClass: string;
}

export const EMPTY_FILTER: TxnFilter = { view: "lines", accounts: [], from: "", to: "", status: "", categories: [], counterparty: "", min: "", max: "", q: "", dims: {}, chain: "", cashClass: "" };

function list(v: string | undefined): string[] {
  return v ? v.split(",").filter(Boolean) : [];
}

/** filterFromQuery reads the filter of /txns from its query. "month" is
 *  a shorthand for from = to = month (a drill-down link). */
export function filterFromQuery(q: Record<string, string>): TxnFilter {
  const dims: Record<string, string> = {};
  for (const [k, v] of Object.entries(q)) {
    if (k.startsWith("dim.") && v) {
      dims[k.slice(4)] = v;
    }
  }
  const view: TxnView = q.view === "chains" || q.view === "transfers" ? q.view : "lines";
  return {
    view,
    accounts: list(q.account),
    from: q.month || q.from || "",
    to: q.month || q.to || "",
    status: q.status ?? "",
    categories: list(q.category),
    counterparty: q.counterparty ?? "",
    min: q.min ?? "",
    max: q.max ?? "",
    q: q.q ?? "",
    dims,
    chain: q.chain ?? "",
    cashClass: q.cash_class ?? "",
  };
}

/** filterToQuery writes a filter back (the entity is added by the caller). */
export function filterToQuery(f: TxnFilter): Record<string, string> {
  const q: Record<string, string> = {};
  if (f.view !== "lines") q.view = f.view;
  if (f.accounts.length) q.account = f.accounts.join(",");
  if (f.from) q.from = f.from;
  if (f.to) q.to = f.to;
  if (f.status) q.status = f.status;
  if (f.categories.length) q.category = f.categories.join(",");
  if (f.counterparty) q.counterparty = f.counterparty;
  if (f.min) q.min = f.min;
  if (f.max) q.max = f.max;
  if (f.q) q.q = f.q;
  if (f.chain) q.chain = f.chain;
  if (f.cashClass) q.cash_class = f.cashClass;
  for (const k of Object.keys(f.dims).sort()) {
    if (f.dims[k]) q[`dim.${k}`] = f.dims[k];
  }
  return q;
}

/** drillHref turns a report's drill (a query of /api/txns, or a path)
 *  into a link of this app. */
export function drillHref(drill: string): string {
  if (drill.startsWith("/")) {
    // the reports name a few places by their plain path
    const [path, query] = drill.split("?");
    const moved: Record<string, string> = { "/accounts": "/setup/accounts", "/imports": "/setup/imports", "/rates": "/setup/rates", "/contracts": "/setup/contracts" };
    return moved[path] ? `${moved[path]}${query ? `?${query}` : ""}` : drill;
  }
  return `/txns?${drill.replace(/^\?/, "")}`;
}
