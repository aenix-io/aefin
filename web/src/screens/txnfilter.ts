// The Transactions screen's filter over the lines held in memory: a pure
// function of the lines and the URL's filter, fast enough for 10 000 lines
// in well under 50 ms (amounts and search text are indexed once per line).

import { descendants, fold } from "../cats";
import * as d from "../dec";
import type { TxnFilter } from "../routes";
import type { Category, Txn } from "../types";

interface Index {
  abs: bigint;
  usd: bigint;
  ent: bigint;
  text: string;
  cats: string[];
  month: string;
}

const cache = new WeakMap<Txn, Index>();

/** indexOf: the line's amounts as units and its search text, computed once. */
export function indexOf(t: Txn): Index {
  let ix = cache.get(t);
  if (!ix) {
    const a = d.parse(t.amount);
    ix = {
      abs: a < 0n ? -a : a,
      usd: d.parse(t.usd_amount),
      ent: d.parse(t.entity_amount),
      text: fold([t.counterparty, t.description, t.reference, t.vs, t.note, t.id, t.tx_hash].filter(Boolean).join(" ")),
      cats: t.splits.map((s) => s.category),
      month: t.date.slice(0, 7),
    };
    cache.set(t, ix);
  }
  return ix;
}

export interface Prepared {
  entity: string;
  accounts: Set<string> | null;
  from: string;
  to: string;
  statuses: Set<string> | null;
  cats: Set<string> | null;
  counterparty: string;
  min: bigint | null;
  max: bigint | null;
  words: string[];
  dims: [string, string][];
  /** cash: the categories of the cash-flow class, or null. */
  cash: { cls: string; cats: Set<string> } | null;
}

/** prepare turns the filter into sets and units once per change. */
export function prepare(f: TxnFilter, entity: string, categories: readonly Category[]): Prepared {
  let cats: Set<string> | null = null;
  if (f.categories.length) {
    cats = new Set<string>();
    for (const c of f.categories) {
      if (c === "none") cats.add("");
      else for (const x of descendants(categories, c)) cats.add(x);
    }
  }
  const status = f.status === "unconfirmed" ? "new,suggested" : f.status;
  const parse = (s: string) => {
    const t = s ? d.parseTyped(s) : null;
    if (t === null) return null;
    const u = d.parse(t);
    return u < 0n ? -u : u;
  };
  return {
    entity,
    accounts: f.accounts.length ? new Set(f.accounts) : null,
    from: f.from,
    to: f.to,
    statuses: status ? new Set(status.split(",")) : null,
    cats,
    counterparty: f.counterparty,
    min: parse(f.min),
    max: parse(f.max),
    words: fold(f.q).split(/\s+/).filter(Boolean),
    dims: Object.entries(f.dims).filter(([, v]) => v),
    cash: f.cashClass ? { cls: f.cashClass, cats: new Set(categories.filter((c) => c.cash_class === f.cashClass).map((c) => c.id)) } : null,
  };
}

/** matches: whether one line passes the prepared filter. */
export function matches(t: Txn, p: Prepared): boolean {
  if (p.entity && t.entity !== p.entity) return false;
  if (p.accounts && !p.accounts.has(t.account)) return false;
  const ix = indexOf(t);
  if (p.from && ix.month < p.from) return false;
  if (p.to && ix.month > p.to) return false;
  if (p.statuses && !p.statuses.has(t.status)) return false;
  if (p.counterparty && t.counterparty_id !== p.counterparty) return false;
  if (p.min !== null && ix.abs < p.min) return false;
  if (p.max !== null && ix.abs > p.max) return false;
  if (p.cats) {
    let hit = false;
    for (const c of ix.cats.length ? ix.cats : [""]) {
      if (p.cats.has(c ?? "")) {
        hit = true;
        break;
      }
    }
    if (!hit) return false;
  }
  if (p.cash) {
    const { cls, cats } = p.cash;
    if (!t.splits.some((s) => (s.cash_class ? s.cash_class === cls : cats.has(s.category)))) return false;
  }
  for (const [k, v] of p.dims) {
    if (!t.splits.some((s) => s.dims?.[k] === v)) return false;
  }
  for (const w of p.words) {
    if (!ix.text.includes(w)) return false;
  }
  return true;
}

/** filterTxns: the lines that pass, newest first (as the server sends). */
export function filterTxns(all: readonly Txn[], f: TxnFilter, entity: string, categories: readonly Category[]): Txn[] {
  const p = prepare(f, entity, categories);
  const out: Txn[] = [];
  for (const t of all) {
    if (matches(t, p)) out.push(t);
  }
  return out;
}

/** totals: the sum in USD and, when every line is of one entity, in its
 *  currency (exact). */
export function totals(list: readonly Txn[]): { usd: string; entity: string | null; entityId: string | null } {
  let usd = 0n;
  let ent = 0n;
  let id: string | null = list[0]?.entity ?? null;
  for (const t of list) {
    const ix = indexOf(t);
    usd += ix.usd;
    ent += ix.ent;
    if (id !== null && t.entity !== id) id = null;
  }
  return { usd: d.str(usd), entity: id ? d.str(ent) : null, entityId: id };
}
