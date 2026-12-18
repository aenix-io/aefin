// CSV mapping preview: how the first rows of a CSV statement read under a
// mapping, before anything is imported. The server parses for real; this
// shows the person what the columns they chose produce, with the rows that
// do not read marked.

import * as d from "../../dec";
import type { CsvMapping } from "../../types";

export interface PreviewRow {
  date: string;
  amount: string;
  currency: string;
  counterparty: string;
  description: string;
  balance: string;
  problems: string[];
}

export interface Preview {
  rows: PreviewRow[];
  from: string;
  to: string;
  inflow: string;
  outflow: string;
  bad: number;
}

/** column: the index a mapping value names (a header, or an index). */
export function column(headers: readonly string[], ref: string | undefined): number {
  if (!ref) return -1;
  const i = headers.findIndex((h) => h.trim().toLowerCase() === ref.trim().toLowerCase());
  if (i >= 0) return i;
  return /^\d+$/.test(ref) ? Number(ref) : -1;
}

const DATE_RE: Record<string, RegExp> = {
  "YYYY-MM-DD": /^(?<y>\d{4})-(?<m>\d{1,2})-(?<d>\d{1,2})/,
  "YYYY/MM/DD": /^(?<y>\d{4})\/(?<m>\d{1,2})\/(?<d>\d{1,2})/,
  "DD.MM.YYYY": /^(?<d>\d{1,2})\.\s*(?<m>\d{1,2})\.\s*(?<y>\d{4})/,
  "DD.MM.YY": /^(?<d>\d{1,2})\.(?<m>\d{1,2})\.(?<y>\d{2})$/,
  "DD-MM-YYYY": /^(?<d>\d{1,2})-(?<m>\d{1,2})-(?<y>\d{4})/,
  "DD/MM/YYYY": /^(?<d>\d{1,2})\/(?<m>\d{1,2})\/(?<y>\d{4})/,
  "MM/DD/YYYY": /^(?<m>\d{1,2})\/(?<d>\d{1,2})\/(?<y>\d{4})/,
  YYYYMMDD: /^(?<y>\d{4})(?<m>\d{2})(?<d>\d{2})$/,
};
export const DATE_FORMATS = Object.keys(DATE_RE);

/** readDate: an ISO date from text in a named format, or "" when it does
 *  not read (no format tries them in order). */
export function readDate(text: string, format?: string): string {
  const t = text.trim();
  const tries = format && DATE_RE[format] ? [format] : DATE_FORMATS;
  for (const f of tries) {
    const m = DATE_RE[f].exec(t);
    if (!m?.groups) continue;
    let y = Number(m.groups.y);
    if (y < 100) y += 2000;
    const mo = Number(m.groups.m);
    const da = Number(m.groups.d);
    if (mo < 1 || mo > 12 || da < 1 || da > 31) continue;
    return `${y}-${String(mo).padStart(2, "0")}-${String(da).padStart(2, "0")}`;
  }
  return "";
}

/** readAmount: an exact decimal from bank text in the given decimal
 *  convention ("," means 1 234,56), or null. */
export function readAmount(text: string, decimal?: string): string | null {
  let t = text.trim().replace(/[\s\u00a0\u202f']/g, "").replace(/[A-Za-z$€£¥₽]+/g, "");
  if (!t) return null;
  if (t.endsWith("-")) t = `-${t.slice(0, -1)}`;
  if (/^\(.*\)$/.test(t)) t = `-${t.slice(1, -1)}`;
  if (decimal === ",") t = t.replace(/\./g, "").replace(",", ".");
  else if (decimal === ".") t = t.replace(/,/g, "");
  else return d.parseTyped(t);
  return /^[+-]?\d+(\.\d+)?$/.test(t) ? d.str(d.parse(t)) : null;
}

/** preview: the first rows read under the mapping. */
export function preview(headers: readonly string[], rows: readonly string[][], m: CsvMapping, currency: string, limit = 20): Preview {
  const col = (k: keyof CsvMapping) => column(headers, m[k] as string | undefined);
  const ci = { date: col("date"), amount: col("amount"), credit: col("credit"), debit: col("debit"), currency: col("currency"), cp: col("counterparty"), desc: col("description"), bal: col("balance") };
  const out: PreviewRow[] = [];
  let inflow = "0";
  let outflow = "0";
  let bad = 0;
  const dates: string[] = [];
  for (const r of rows) {
    const cell = (i: number) => (i >= 0 ? (r[i] ?? "") : "");
    const problems: string[] = [];
    const date = readDate(cell(ci.date), m.date_format || undefined);
    if (ci.date < 0) problems.push("No date column.");
    else if (!date) problems.push(`The date "${cell(ci.date)}" does not read.`);
    let amount: string | null = null;
    if (ci.amount >= 0) {
      amount = readAmount(cell(ci.amount), m.decimal || undefined);
      if (amount === null) problems.push(`The amount "${cell(ci.amount)}" does not read.`);
    } else if (ci.credit >= 0 || ci.debit >= 0) {
      const c = cell(ci.credit).trim() ? readAmount(cell(ci.credit), m.decimal || undefined) : "0";
      const dd = cell(ci.debit).trim() ? readAmount(cell(ci.debit), m.decimal || undefined) : "0";
      if (c === null || dd === null) problems.push("The money in or money out column does not read.");
      else amount = d.sub(d.abs(c), d.abs(dd));
    } else problems.push("No amount column, nor money in and money out columns.");
    if (problems.length) bad++;
    if (amount !== null) {
      if (d.isNeg(amount)) outflow = d.add(outflow, amount);
      else inflow = d.add(inflow, amount);
    }
    if (date) dates.push(date);
    if (out.length < limit)
      out.push({
        date,
        amount: amount ?? "",
        currency: cell(ci.currency).trim().toUpperCase() || currency,
        counterparty: cell(ci.cp),
        description: cell(ci.desc),
        balance: ci.bal >= 0 ? (readAmount(cell(ci.bal), m.decimal || undefined) ?? "") : "",
        problems,
      });
  }
  dates.sort();
  return { rows: out, from: dates[0] ?? "", to: dates.at(-1) ?? "", inflow, outflow, bad };
}

/** balanceGap: closing − (opening + movements) of an import; "0" when the
 *  statement adds up. */
export function balanceGap(opening: string, movements: string, closing: string): string {
  return d.sub(closing, d.add(opening, movements));
}
