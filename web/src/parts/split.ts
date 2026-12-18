// The split editor's logic: rows of amount or share, the remainder going to
// the last row as one types, and "Left to split" until the parts add up to
// the bank amount exactly. All arithmetic is on decimal strings (dec.ts).

import * as d from "../dec";
import type { Dims, Split, Template } from "../types";

export interface SplitRow {
  /** amount: the row's amount as a decimal string (signed like the total). */
  amount: string;
  /** share: the percent text the person typed ("60"), "" when by amount. */
  share: string;
  category: string;
  dims: Dims;
  memo: string;
  /** text: what the amount field shows while it is being typed. */
  text?: string;
}

export interface SplitState {
  total: string;
  currency: string;
  places: number;
  rows: SplitRow[];
}

/** fromSplits starts the editor from a transaction's splits. */
export function fromSplits(total: string, currency: string, splits: readonly Split[]): SplitState {
  const places = d.placesOf(currency);
  const rows: SplitRow[] = splits.length
    ? splits.map((s) => ({
        amount: d.str(d.parse(s.amount)),
        share: s.share && !d.isZero(s.share) ? trimPct(d.mul(s.share, "100")) : "",
        category: s.category ?? "",
        dims: { ...(s.dims ?? {}) },
        memo: s.memo ?? "",
      }))
    : [{ amount: d.str(d.parse(total)), share: "", category: "", dims: {}, memo: "" }];
  return { total: d.str(d.parse(total)), currency, places, rows };
}

function trimPct(s: string): string {
  return d.round(s, 4);
}

/** signed: an amount typed as a magnitude takes the total's sign, so
 *  "300" on a −1000 payment reads as −300. */
export function signed(total: string, typed: string): string {
  if (d.isNeg(total) && !d.isNeg(typed)) {
    return d.neg(typed);
  }
  if (!d.isNeg(total) && d.isNeg(typed) && !d.isZero(total)) {
    return typed;
  }
  return typed;
}

/** left: the part of the total not yet split (zero when they add up). */
export function left(s: SplitState): string {
  return d.remainder(
    s.total,
    s.rows.map((r) => r.amount),
  );
}

/** balanced: the rows add up to the total exactly. */
export function balanced(s: SplitState): boolean {
  return d.isZero(left(s));
}

/** fillLast puts the remainder into the last row unless it is the row
 *  being edited. */
function fillLast(s: SplitState, edited: number): SplitState {
  const last = s.rows.length - 1;
  if (last <= 0 || edited === last) {
    return s;
  }
  const amounts = d.withRemainderLast(
    s.total,
    s.rows.map((r) => r.amount),
  );
  const rows = s.rows.map((r, i) => (i === last ? { ...r, amount: amounts[last], share: r.share ? shareText(amounts[last], s.total) : "" } : r));
  return { ...s, rows };
}

function shareText(amount: string, total: string): string {
  if (d.isZero(total)) {
    return "";
  }
  return trimPct(d.mul(d.shareOf(amount, total), "100"));
}

/** setAmount: the person typed an amount into row i. An unreadable text
 *  keeps the row's amount and is returned in error. */
export function setAmount(s: SplitState, i: number, text: string): { state: SplitState; error?: string } {
  const t = d.parseTyped(text);
  if (t === null) {
    return { state: s, error: "Type a number, such as 1200 or 1 200.50." };
  }
  const amount = d.round(signed(s.total, t), s.places);
  const rows = s.rows.map((r, k) => (k === i ? { ...r, amount, share: "" } : r));
  return { state: fillLast({ ...s, rows }, i) };
}

/** setShare: the person typed a percent into row i; its amount is the
 *  total times the share, rounded to the currency's minor unit. */
export function setShare(s: SplitState, i: number, text: string): { state: SplitState; error?: string } {
  const share = d.parsePercent(text);
  if (share === null || d.isNeg(share) || d.cmp(share, "1") > 0) {
    return { state: s, error: "Type a percent from 0 to 100." };
  }
  const amount = d.shareAmount(s.total, share, s.places);
  const rows = s.rows.map((r, k) => (k === i ? { ...r, amount, share: trimPct(d.mul(share, "100")) } : r));
  return { state: fillLast({ ...s, rows }, i) };
}

export function setCategory(s: SplitState, i: number, category: string): SplitState {
  return { ...s, rows: s.rows.map((r, k) => (k === i ? { ...r, category } : r)) };
}

export function setDim(s: SplitState, i: number, kind: string, value: string): SplitState {
  return {
    ...s,
    rows: s.rows.map((r, k) => {
      if (k !== i) return r;
      const dims = { ...r.dims };
      if (value) dims[kind] = value;
      else delete dims[kind];
      return { ...r, dims };
    }),
  };
}

export function setMemo(s: SplitState, i: number, memo: string): SplitState {
  return { ...s, rows: s.rows.map((r, k) => (k === i ? { ...r, memo } : r)) };
}

/** addRow adds a row holding what is left (zero when balanced). */
export function addRow(s: SplitState): SplitState {
  const rest = left(s);
  const prev = s.rows[s.rows.length - 1];
  return { ...s, rows: [...s.rows, { amount: rest, share: "", category: "", dims: { ...(prev?.dims ?? {}) }, memo: "" }] };
}

/** removeRow drops row i; the last row takes the remainder. */
export function removeRow(s: SplitState, i: number): SplitState {
  if (s.rows.length <= 1) {
    return s;
  }
  const rows = s.rows.filter((_, k) => k !== i);
  return fillLast({ ...s, rows }, -1);
}

/** problems: why the split cannot be saved yet, in order. */
export function problems(s: SplitState): string[] {
  const out: string[] = [];
  if (!balanced(s)) {
    out.push("The parts do not add up to the bank amount.");
  }
  if (s.rows.some((r) => !r.category)) {
    out.push("Every part needs a category.");
  }
  return out;
}

/** toSplits: the splits to save. */
export function toSplits(s: SplitState): Split[] {
  return s.rows.map((r) => {
    const out: Split = { amount: r.amount, category: r.category };
    if (r.share) out.share = d.str(d.divUnits(d.parse(d.parseTyped(r.share) ?? "0"), d.parse("100")));
    if (Object.keys(r.dims).length) out.dims = r.dims;
    if (r.memo) out.memo = r.memo;
    return out;
  });
}

/** toTemplate: the split as a template (shares of the total). */
export function toTemplate(s: SplitState, name: string): Template {
  const shares = s.rows.map((r) => (d.isZero(s.total) ? "0" : d.round(d.shareOf(r.amount, s.total), 6)));
  // the last share takes the rounding remainder, so they sum to 1
  const fixed = d.withRemainderLast("1", shares);
  return {
    id: "",
    name,
    parts: s.rows.map((r, i) => ({ share: fixed[i], category: r.category, dims: Object.keys(r.dims).length ? r.dims : undefined, memo: r.memo || undefined })),
  };
}

/** applyTemplate: a template's parts on a total (shares, then fixed
 *  amounts), the last share part taking the remainder. */
export function applyTemplate(total: string, currency: string, t: Template): SplitState {
  const places = d.placesOf(currency);
  const fixed = t.parts.map((p) => (p.amount ? d.round(signed(total, d.abs(p.amount)), places) : null));
  const rest = d.remainder(
    total,
    fixed.map((f) => f ?? "0"),
  );
  const shareIdx = t.parts.map((_, i) => (fixed[i] === null ? i : -1)).filter((i) => i >= 0);
  const shareAmounts = d.sharesToAmounts(
    rest,
    shareIdx.map((i) => t.parts[i].share ?? "0"),
    places,
  );
  const rows: SplitRow[] = t.parts.map((p, i) => {
    const k = shareIdx.indexOf(i);
    return {
      amount: fixed[i] ?? shareAmounts[k],
      share: fixed[i] === null && p.share ? trimPct(d.mul(p.share, "100")) : "",
      category: p.category,
      dims: { ...(p.dims ?? {}) },
      memo: p.memo ?? "",
    };
  });
  return { total: d.str(d.parse(total)), currency, places, rows };
}
