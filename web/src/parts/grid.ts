// The budget grid's pure parts: categories × 12 months, the sign of what is
// typed into an expense row, pasting a block from a spreadsheet, row and
// column totals, and the lines the API stores.

import * as d from "../dec";
import type { BudgetLine } from "../types";

/** Cells: row (category) → month index 0..11 → amount ("" when not set). */
export type Cells = Record<string, string[]>;

export const OUTFLOW_KINDS = new Set(["expense", "cogs", "tax"]);

/** signFor: an amount typed into an expense row is money out, so a plain
 *  "5000" is stored as −5000; a typed minus is kept as it is. */
export function signFor(kind: string, typed: string): string {
  if (OUTFLOW_KINDS.has(kind) && !d.isNeg(typed)) {
    return d.neg(typed);
  }
  return typed;
}

export function monthsOf(year: number): string[] {
  return Array.from({ length: 12 }, (_, i) => `${year}-${String(i + 1).padStart(2, "0")}`);
}

/** cellsFromLines lays budget lines out on the grid. */
export function cellsFromLines(lines: readonly BudgetLine[], year: number): Cells {
  const ms = monthsOf(year);
  const out: Cells = {};
  for (const l of lines) {
    const i = ms.indexOf(l.month);
    if (i < 0) continue;
    const row = out[l.category] ?? Array(12).fill("");
    row[i] = row[i] ? d.add(row[i], l.amount) : d.str(d.parse(l.amount));
    out[l.category] = row;
  }
  return out;
}

/** linesFromCells: the non-empty cells as budget lines. */
export function linesFromCells(cells: Cells, year: number): BudgetLine[] {
  const ms = monthsOf(year);
  const out: BudgetLine[] = [];
  for (const cat of Object.keys(cells).sort()) {
    cells[cat].forEach((v, i) => {
      if (v !== "" && !d.isZero(v)) out.push({ category: cat, month: ms[i], amount: v });
    });
  }
  return out;
}

/** changedLines: the cells that differ from before, including cleared
 *  ones as zero (PUT accepts the changed cells). */
export function changedLines(before: Cells, after: Cells, year: number): BudgetLine[] {
  const ms = monthsOf(year);
  const cats = new Set([...Object.keys(before), ...Object.keys(after)]);
  const out: BudgetLine[] = [];
  for (const cat of [...cats].sort()) {
    for (let i = 0; i < 12; i++) {
      const a = before[cat]?.[i] ?? "";
      const b = after[cat]?.[i] ?? "";
      if (d.cmp(a || "0", b || "0") !== 0) out.push({ category: cat, month: ms[i], amount: b || "0" });
    }
  }
  return out;
}

/** parseClipboard: rows and cells of a spreadsheet selection (tab
 *  separated, a line per row). */
export function parseClipboard(text: string): string[][] {
  const lines = text.replace(/\r\n?/g, "\n").split("\n");
  while (lines.length && lines[lines.length - 1] === "") lines.pop();
  return lines.map((l) => l.split("\t"));
}

export interface PasteResult {
  cells: Cells;
  /** bad: cells whose text is not a number ("row label: text"). */
  bad: string[];
  changed: number;
}

/** pasteBlock writes a block at (row, col): rows are the grid's editable
 *  category ids in order, kinds their kinds; what does not fit is cut off.
 *  An empty cell of the block clears the cell. */
export function pasteBlock(cells: Cells, rows: readonly string[], kinds: readonly string[], at: { row: number; col: number }, block: string[][]): PasteResult {
  const out: Cells = { ...cells };
  const bad: string[] = [];
  let changed = 0;
  block.forEach((line, r) => {
    const ri = at.row + r;
    if (ri >= rows.length) return;
    const cat = rows[ri];
    const row = [...(out[cat] ?? Array(12).fill(""))];
    line.forEach((text, c) => {
      const ci = at.col + c;
      if (ci >= 12) return;
      if (text.trim() === "") {
        if (row[ci] !== "") changed++;
        row[ci] = "";
        return;
      }
      const v = d.parseTyped(text);
      if (v === null) {
        bad.push(`${cat} ${ci + 1}: ${text}`);
        return;
      }
      row[ci] = signFor(kinds[ri] ?? "", v);
      changed++;
    });
    out[cat] = row;
  });
  return { cells: out, bad, changed };
}

/** rowTotal: the year of a category. */
export function rowTotal(row: readonly string[] | undefined): string {
  return d.sum(row ?? []);
}

/** colTotal: one month over the given rows. */
export function colTotal(cells: Cells, rows: readonly string[], col: number): string {
  return d.sum(rows.map((r) => cells[r]?.[col] ?? ""));
}

/** subtreeRow: a parent's months as the sums of its leaves. */
export function sumRows(cells: Cells, rows: readonly string[]): string[] {
  // a month where no row below has a figure stays empty, as the rows do
  return Array.from({ length: 12 }, (_, i) => (rows.some((r) => (cells[r]?.[i] ?? "") !== "") ? colTotal(cells, rows, i) : ""));
}

/** toCSV: the grid as the import format (category id, then 12 months). */
export function toCSV(cells: Cells, year: number): string {
  const head = ["category", ...monthsOf(year)].join(",");
  const body = Object.keys(cells)
    .sort()
    .map((c) => [c, ...cells[c]].join(","));
  return [head, ...body].join("\n");
}
