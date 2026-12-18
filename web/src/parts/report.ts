// The report renderer's pure parts: how a cell reads by its column kind
// and currency, which rows are totals, and how series become charts.

import { toNumber } from "../dec";
import { count, day, money, months, pct } from "../fmt";
import type { Cell, Column, Report, Row, Series } from "../types";

/** cellText: a cell as text by its column's kind; money in the column's
 *  currency, else the report's. */
export function cellText(cell: Cell | undefined, col: Column, currency: string): string {
  if (!cell) {
    return "";
  }
  if (cell.t !== undefined && cell.t !== "" && (cell.n === undefined || cell.n === null)) {
    return col.kind === "date" ? day(cell.t) : cell.t;
  }
  if (cell.n === undefined || cell.n === null) {
    return cell.t ?? "";
  }
  switch (col.kind) {
    case "money":
      return money(cell.n, col.currency || currency);
    case "pct":
      return pct(cell.n);
    case "int":
      return count(cell.n);
    case "months":
      return months(cell.n);
    case "date":
      return cell.t ? day(cell.t) : cell.n;
    default:
      return cell.t || cell.n;
  }
}

/** rowCurrency: the currency of one money cell. A column without its own
 *  currency that holds amounts in each entity's currency ("local", or a
 *  label naming the entity currency) takes the row's currency cell; others
 *  take the column's or the report's. */
export function rowCurrency(row: Row, col: Column, currency: string): string {
  if (col.currency) return col.currency;
  const own = row.cells.currency?.t;
  if (own && (col.key === "local" || /entity currency|local/i.test(col.label))) return own;
  return currency;
}

/** numeric: the column is aligned right. */
export function numeric(col: Column): boolean {
  return col.kind === "money" || col.kind === "pct" || col.kind === "int" || col.kind === "months";
}

/** negativeCell: a number below zero (shown in red). */
export function negativeCell(cell: Cell | undefined, col: Column): boolean {
  return numeric(col) && !!cell?.n && cell.n.trim().startsWith("-") && toNumber(cell.n) !== 0;
}

/** rowClass: the row's look by its kind and level. */
export function rowClass(row: Row): string {
  const k = row.kind === "total" ? " fin-row-total" : row.kind === "subtotal" ? " fin-row-subtotal" : "";
  return `fin-level-${Math.min(row.level ?? 0, 6)}${k}${row.drill ? " fin-row-drill" : ""}`;
}

/** indent: the first cell's left padding for the tree level, in px. */
export function indent(row: Row): number {
  return 8 + Math.min(row.level ?? 0, 8) * 16;
}

export interface ChartGroup {
  key: string;
  categories: string[];
  series: Series[];
  /** signed: some value is below zero. */
  signed: boolean;
  kind: "bar" | "line" | "mixed";
}

/** chartGroups: series sharing the same x labels go into one chart, at
 *  most four per chart (the four categorical colours). */
export function chartGroups(report: Pick<Report, "series">): ChartGroup[] {
  const byX = new Map<string, Series[]>();
  for (const s of report.series ?? []) {
    const key = s.points.map((p) => p.x).join("|");
    const list = byX.get(key) ?? [];
    list.push(s);
    byX.set(key, list);
  }
  const out: ChartGroup[] = [];
  for (const [key, list] of byX) {
    for (let i = 0; i < list.length; i += 4) {
      const series = list.slice(i, i + 4);
      const kinds = new Set(series.map((s) => (s.kind === "line" || s.kind === "area" ? "line" : "bar")));
      out.push({
        key: `${key}#${i}`,
        categories: series[0].points.map((p) => p.x),
        series,
        signed: series.some((s) => s.points.some((p) => toNumber(p.y) < 0)),
        kind: kinds.size > 1 ? "mixed" : kinds.has("line") ? "line" : "bar",
      });
    }
  }
  return out;
}

/** xLabel: an x label as it reads on an axis: "2026-03" → "Mar", a week
 *  "2026-W12" stays. */
export function xLabel(x: string, all: readonly string[]): string {
  if (/^\d{4}-\d{2}$/.test(x)) {
    const names = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
    const years = new Set(all.map((a) => a.slice(0, 4)));
    const n = names[Number(x.slice(5)) - 1] ?? x;
    return years.size > 1 && x.endsWith("-01") ? `${n} ${x.slice(2, 4)}` : n;
  }
  if (/^\d{4}-\d{2}-\d{2}$/.test(x)) {
    return day(x, x);
  }
  // forecast weeks come as "Week 3 (2027-01-01)": the date alone is shorter
  const week = /^Week \d+ \((\d{4}-\d{2}-\d{2})\)$/.exec(x);
  if (week) {
    return day(week[1], week[1]);
  }
  return x;
}
