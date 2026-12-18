// Receivables arithmetic: the ageing buckets of what is still owed and the
// average number of days customers take to pay. Exact per currency.

import * as d from "../dec";
import type { InvoiceRow } from "../types";

export const BUCKETS = ["current", "1-30", "31-60", "61-90", "90+"] as const;
export type Bucket = (typeof BUCKETS)[number];
export const BUCKET_LABEL: Record<Bucket, string> = { current: "Not yet due", "1-30": "1–30 days", "31-60": "31–60 days", "61-90": "61–90 days", "90+": "Over 90 days" };

export function bucketOf(daysOverdue: number): Bucket {
  if (daysOverdue <= 0) return "current";
  if (daysOverdue <= 30) return "1-30";
  if (daysOverdue <= 60) return "31-60";
  if (daysOverdue <= 90) return "61-90";
  return "90+";
}

export interface Ageing {
  currency: string;
  buckets: Record<Bucket, string>;
  total: string;
  count: number;
}

/** ageing: outstanding amounts by bucket, one row per currency, of the
 *  invoices that are not drafts nor written off. */
export function ageing(rows: readonly InvoiceRow[]): Ageing[] {
  const by = new Map<string, Ageing>();
  for (const r of rows) {
    if (r.status === "draft" || r.state.status === "written_off" || r.state.status === "draft") continue;
    if (d.isZero(r.state.outstanding)) continue;
    const a = by.get(r.currency) ?? { currency: r.currency, buckets: { current: "0", "1-30": "0", "31-60": "0", "61-90": "0", "90+": "0" }, total: "0", count: 0 };
    const b = bucketOf(r.state.days_overdue);
    a.buckets[b] = d.add(a.buckets[b], r.state.outstanding);
    a.total = d.add(a.total, r.state.outstanding);
    a.count++;
    by.set(r.currency, a);
  }
  return [...by.values()].sort((x, y) => d.cmp(y.total, x.total));
}

function daysBetween(a: string, b: string): number {
  return Math.round((Date.parse(`${b}T00:00:00Z`) - Date.parse(`${a}T00:00:00Z`)) / 86400000);
}

/** dso: days from issue to full payment, weighted by the invoice total, over
 *  the invoices paid in the year before today; null without any. */
export function dso(rows: readonly InvoiceRow[], today: string): number | null {
  let weight = 0;
  let sum = 0;
  for (const r of rows) {
    const paid = r.state.paid_date;
    if (r.direction !== "issued" || r.state.status !== "paid" || !paid) continue;
    if (daysBetween(paid, today) > 365) continue;
    const w = Math.abs(d.toNumber(r.total)) || 1;
    weight += w;
    sum += w * Math.max(0, daysBetween(r.issue_date, paid));
  }
  return weight ? sum / weight : null;
}
