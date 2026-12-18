// How numbers read in aefin: money in its currency with its decimals and
// grouped thousands, a real minus sign for negatives, percentages, months
// and days. Money is formatted from the decimal string, never through a
// float, so what the screen shows is exactly what the server holds.

import { isFiat, parse, placesOf, roundUnits, str, toNumber, PLACES } from "./dec";

export const MINUS = "\u2212";

const PREFIX: Record<string, string> = { USD: "$", EUR: "€", GBP: "£" };

/** group writes the integer part with comma thousands. */
function group(int: string): string {
  return int.replace(/\B(?=(\d{3})+(?!\d))/g, ",");
}

/** formatDecimal writes a decimal string with exactly places decimals,
 *  grouped, with a minus sign. */
export function formatDecimal(value: string | null | undefined, places: number, opts: { plus?: boolean } = {}): string {
  const u = roundUnits(parse(value ?? "0"), places);
  const neg = u < 0n;
  const s = str(neg ? -u : u);
  const [int, frac = ""] = s.split(".");
  const body = places > 0 ? `${group(int)}.${frac.padEnd(places, "0").slice(0, places)}` : group(int);
  if (neg) {
    return MINUS + body;
  }
  return opts.plus && u > 0n ? `+${body}` : body;
}

/** tokenPlaces: a token shows its significant decimals, at least two and
 *  at most eight. */
function tokenPlaces(value: string): number {
  const frac = str(parse(value)).split(".")[1] ?? "";
  return Math.max(2, Math.min(PLACES, frac.length));
}

export interface MoneyOpts {
  /** whole: no decimals (KPI tiles, chart axes). */
  whole?: boolean;
  /** plus: write "+" before a positive amount (differences). */
  plus?: boolean;
  /** code: always write the currency code after the number. */
  code?: boolean;
}

/** money: "$1,234.50", "€−12.00" is never written: "−€12.00"; "12,500.00 CZK";
 *  "0.25 BTC". */
export function money(value: string | null | undefined, currency: string, opts: MoneyOpts = {}): string {
  const c = (currency || "").toUpperCase();
  const places = opts.whole ? 0 : isFiat(c) || !c ? placesOf(c || "USD") : tokenPlaces(value ?? "0");
  const n = formatDecimal(value, places, { plus: opts.plus });
  const neg = n.startsWith(MINUS);
  const plus = n.startsWith("+");
  const body = neg || plus ? n.slice(1) : n;
  const sign = neg ? MINUS : plus ? "+" : "";
  if (!c) {
    return sign + body;
  }
  if (PREFIX[c] && !opts.code) {
    return `${sign}${PREFIX[c]}${body}`;
  }
  return `${sign}${body} ${c}`;
}

/** moneyShort: a compact amount for tiles and axes: "$1.2M", "$840k",
 *  "−312k CZK". */
export function moneyShort(value: string | number | null | undefined, currency: string): string {
  const n = typeof value === "number" ? value : toNumber(value);
  const a = Math.abs(n);
  const c = (currency || "").toUpperCase();
  let body: string;
  if (a >= 1e9) {
    body = `${trim(a / 1e9)}B`;
  } else if (a >= 1e6) {
    body = `${trim(a / 1e6)}M`;
  } else if (a >= 1e4) {
    body = `${Math.round(a / 1e3)}k`;
  } else if (a >= 1e3) {
    body = `${trim(a / 1e3)}k`;
  } else {
    body = `${Math.round(a)}`;
  }
  const sign = n < 0 && body !== "0" ? MINUS : "";
  if (PREFIX[c]) {
    return `${sign}${PREFIX[c]}${body}`;
  }
  return c ? `${sign}${body} ${c}` : sign + body;
}

function trim(n: number): string {
  return n.toFixed(1).replace(/\.0$/, "");
}

/** pct: a share 0.25 as "25%"; under 10% with one decimal ("4.5%"). */
export function pct(value: string | number | null | undefined, opts: { plus?: boolean } = {}): string {
  const n = (typeof value === "number" ? value : toNumber(value)) * 100;
  const a = Math.abs(n);
  const body = a !== 0 && a < 10 ? a.toFixed(1).replace(/\.0$/, "") : Math.round(a).toString();
  const sign = n < 0 && body !== "0" ? MINUS : opts.plus && n > 0 ? "+" : "";
  return `${sign}${body}%`;
}

/** months: "14.2 months", "1 month". */
export function months(value: string | number | null | undefined): string {
  const n = typeof value === "number" ? value : toNumber(value);
  const body = Math.abs(n) >= 100 ? Math.round(n).toString() : n.toFixed(1).replace(/\.0$/, "");
  return `${body.replace("-", MINUS)} ${body === "1" ? "month" : "months"}`;
}

/** days: "32 days", "1 day". */
export function days(value: string | number | null | undefined): string {
  const n = Math.round(typeof value === "number" ? value : toNumber(value));
  return `${String(n).replace("-", MINUS)} ${Math.abs(n) === 1 ? "day" : "days"}`;
}

/** count: grouped whole number. */
export function count(value: string | number | null | undefined): string {
  const n = Math.round(typeof value === "number" ? value : toNumber(value));
  return (n < 0 ? MINUS : "") + group(String(Math.abs(n)));
}

/** ratio: "1.8×". */
export function ratio(value: string | number | null | undefined): string {
  const n = typeof value === "number" ? value : toNumber(value);
  return `${n.toFixed(n !== 0 && Math.abs(n) < 10 ? 1 : 0).replace("-", MINUS)}×`;
}

/** byUnit formats a KPI or cell by its unit or column kind. */
export function byUnit(value: string | null | undefined, unit: string, currency: string, opts: { short?: boolean; plus?: boolean } = {}): string {
  switch (unit) {
    case "money":
      return opts.short ? moneyShort(value, currency) : money(value, currency, { plus: opts.plus });
    case "pct":
      return pct(value, { plus: opts.plus });
    case "months":
      return months(value);
    case "days":
      return days(value);
    case "ratio":
      return ratio(value);
    case "count":
    case "int":
      return count(value);
    default:
      return value ?? "";
  }
}

/** plural: "1 line", "3 lines". */
export function plural(n: number, one: string, other = `${one}s`): string {
  return `${count(n)} ${n === 1 ? one : other}`;
}

const MONTHS = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];

/** monthName: "2026-03" as "March 2026", short "Mar 2026" or "Mar". */
export function monthName(month: string, style: "long" | "short" | "tiny" = "long"): string {
  const [y, m] = month.split("-");
  const name = MONTHS[Number(m) - 1];
  if (!name) {
    return month;
  }
  if (style === "tiny") {
    return name.slice(0, 3);
  }
  return `${style === "short" ? name.slice(0, 3) : name} ${y}`;
}

/** day: "2026-03-07" as "7 Mar 2026"; within the current year without it. */
export function day(iso: string | null | undefined, today?: string): string {
  if (!iso) {
    return "";
  }
  const [y, m, d] = iso.slice(0, 10).split("-");
  const name = MONTHS[Number(m) - 1]?.slice(0, 3);
  if (!name) {
    return iso;
  }
  return today && today.slice(0, 4) === y ? `${Number(d)} ${name}` : `${Number(d)} ${name} ${y}`;
}

/** isSigned: whether a decimal reads as negative (for the red colour). */
export function negative(value: string | null | undefined): boolean {
  try {
    return parse(value ?? "0") < 0n;
  } catch {
    return false;
  }
}
