// Plan helpers: which budget a route means, and the fact of a year by
// category and month in the entity's currency, from the lines.

import * as d from "../dec";
import type { Cells } from "../parts/grid";
import { monthsOf } from "../parts/grid";
import type { BudgetRef, Txn } from "../types";

/** pickBudget: the budget for an entity and year: the active one, else the
 *  newest by name. */
export function pickBudget(budgets: readonly BudgetRef[], entity: string, year: number): BudgetRef | null {
  const list = budgets.filter((b) => b.entity === entity && b.year === year);
  return list.find((b) => b.active) ?? list[0] ?? null;
}

/** splitInEntity: a split's amount in the entity's currency; the whole
 *  line uses the stored entity amount, a part is converted at the line's
 *  rate. */
export function splitInEntity(t: Txn, amount: string): string {
  if (d.cmp(amount, t.amount) === 0) return t.entity_amount;
  const rate = t.fx?.entity_rate && !d.isZero(t.fx.entity_rate) ? t.fx.entity_rate : "1";
  return d.convert(amount, rate, 2);
}

/** factCells: the lines of one entity and year summed by category and
 *  month (transfers between own accounts are left out by the caller's
 *  category list). */
export function factCells(txns: readonly Txn[], entity: string, year: number): Cells {
  const ms = monthsOf(year);
  const out: Cells = {};
  for (const t of txns) {
    if (t.entity !== entity) continue;
    const i = ms.indexOf(t.date.slice(0, 7));
    if (i < 0) continue;
    for (const s of t.splits) {
      if (!s.category) continue;
      const row = out[s.category] ?? Array(12).fill("");
      row[i] = d.add(row[i] || "0", splitInEntity(t, s.amount));
      out[s.category] = row;
    }
  }
  return out;
}
