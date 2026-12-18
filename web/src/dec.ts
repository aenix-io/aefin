// Exact decimal arithmetic on the API's decimal strings. A value is held as
// a BigInt count of 1e-8 units (the eight places of pkg/fin/dec.go), so
// sums, splits and remainders never pick up float errors. Floats are used
// only for charts (toNumber).

export const PLACES = 8;
const SCALE = 10n ** BigInt(PLACES);

/** Units is a decimal as a BigInt of 1e-8 units. */
export type Units = bigint;

/** parse reads a decimal string ("-1234.5", "0.00000001", "1e3" is not
 *  accepted); empty and missing values read as zero. Throws on anything
 *  else, so a bad server value never turns into a wrong sum. */
export function parse(s: string | number | null | undefined): Units {
  if (s === null || s === undefined || s === "") {
    return 0n;
  }
  if (typeof s === "number") {
    return parse(numberText(s));
  }
  const m = /^\s*([+-]?)(\d*)(?:\.(\d*))?\s*$/.exec(s);
  if (!m || (m[2] === "" && (m[3] ?? "") === "")) {
    throw new Error(`"${s}" is not a decimal number.`);
  }
  const frac = (m[3] ?? "").padEnd(PLACES + 1, "0");
  let units = BigInt(m[2] || "0") * SCALE + BigInt(frac.slice(0, PLACES));
  // round half away from zero on the ninth place
  if (Number(frac[PLACES]) >= 5) {
    units += 1n;
  }
  return m[1] === "-" ? -units : units;
}

function numberText(n: number): string {
  if (!Number.isFinite(n)) {
    return "0";
  }
  return n.toFixed(PLACES);
}

/** str writes units as the canonical decimal string ("-1234.5", "0"). */
export function str(u: Units): string {
  const neg = u < 0n;
  const a = neg ? -u : u;
  const int = a / SCALE;
  const frac = (a % SCALE).toString().padStart(PLACES, "0").replace(/0+$/, "");
  const body = frac ? `${int}.${frac}` : `${int}`;
  return neg && a !== 0n ? `-${body}` : body;
}

export const add = (a: string, b: string): string => str(parse(a) + parse(b));
export const sub = (a: string, b: string): string => str(parse(a) - parse(b));
export const neg = (a: string): string => str(-parse(a));
export const abs = (a: string): string => {
  const u = parse(a);
  return str(u < 0n ? -u : u);
};
export const cmp = (a: string, b: string): number => {
  const d = parse(a) - parse(b);
  return d === 0n ? 0 : d < 0n ? -1 : 1;
};
export const isZero = (a: string | null | undefined): boolean => parse(a) === 0n;
export const isNeg = (a: string | null | undefined): boolean => parse(a) < 0n;
export const sign = (a: string | null | undefined): -1 | 0 | 1 => {
  const u = parse(a);
  return u === 0n ? 0 : u < 0n ? -1 : 1;
};

/** sum adds decimal strings exactly. */
export function sum(values: readonly (string | null | undefined)[]): string {
  let t = 0n;
  for (const v of values) {
    t += parse(v);
  }
  return str(t);
}

/** sumUnits adds without formatting (hot loops). */
export function sumUnits(values: readonly (string | null | undefined)[]): Units {
  let t = 0n;
  for (const v of values) {
    t += parse(v);
  }
  return t;
}

/** roundUnits rounds to places decimals, half away from zero. */
export function roundUnits(u: Units, places: number): Units {
  if (places >= PLACES) {
    return u;
  }
  const step = 10n ** BigInt(PLACES - places);
  const neg = u < 0n;
  const a = neg ? -u : u;
  let q = a / step;
  if ((a % step) * 2n >= step) {
    q += 1n;
  }
  const r = q * step;
  return neg ? -r : r;
}

export const round = (a: string, places: number): string => str(roundUnits(parse(a), places));

/** mulUnits multiplies two unit values (a × b), rounding half away from
 *  zero on the eighth place. */
export function mulUnits(a: Units, b: Units): Units {
  const p = a * b;
  const neg = p < 0n;
  const ap = neg ? -p : p;
  let q = ap / SCALE;
  if ((ap % SCALE) * 2n >= SCALE) {
    q += 1n;
  }
  return neg ? -q : q;
}

export const mul = (a: string, b: string): string => str(mulUnits(parse(a), parse(b)));

/** divUnits divides a by b, rounding half away from zero on the eighth place. */
export function divUnits(a: Units, b: Units): Units {
  if (b === 0n) {
    return 0n;
  }
  const n = a * SCALE;
  const neg = n < 0n !== b < 0n;
  const an = n < 0n ? -n : n;
  const ab = b < 0n ? -b : b;
  let q = an / ab;
  if ((an % ab) * 2n >= ab) {
    q += 1n;
  }
  return neg ? -q : q;
}

export const div = (a: string, b: string): string => str(divUnits(parse(a), parse(b)));

/** toNumber: for charts and percentages only. */
export function toNumber(a: string | null | undefined): number {
  if (!a) {
    return 0;
  }
  const n = Number(a);
  return Number.isFinite(n) ? n : 0;
}

// ---- currencies ----

const FIAT_PLACES: Record<string, number> = { JPY: 0, KRW: 0, HUF: 2, KWD: 3, BHD: 3 };
const FIAT = new Set(["USD", "EUR", "CZK", "GBP", "CHF", "PLN", "HUF", "SEK", "NOK", "DKK", "JPY", "KRW", "KZT", "UZS", "AED", "RUB", "CAD", "AUD", "UAH", "GEL", "TRY", "ILS", "SGD", "HKD", "CNY", "INR", "BRL", "MXN", "KWD", "BHD", "RON", "BGN", "RSD"]);

/** isFiat: an ISO currency, not a token. */
export function isFiat(code: string): boolean {
  return FIAT.has(code.toUpperCase());
}

/** placesOf: the minor unit of a currency: 2 for most money, 0 for JPY,
 *  8 for crypto tokens. */
export function placesOf(code: string): number {
  const c = code.toUpperCase();
  if (c in FIAT_PLACES) {
    return FIAT_PLACES[c];
  }
  return FIAT.has(c) ? 2 : PLACES;
}

// ---- typed input ----

/** parseTyped reads an amount a person typed: "1 234,56", "1,234.56",
 *  "-12.5", "1'000", "12k". A single comma followed by exactly three digits
 *  after one to three digits groups thousands ("1,234"); any other single
 *  comma is a decimal comma ("1,5"). Returns null when it is not a number. */
export function parseTyped(input: string): string | null {
  let s = input.trim().replace(/[\s\u00a0\u202f']/g, "").replace(/^\u2212/, "-");
  if (!s) {
    return null;
  }
  let mult = 1n;
  const suffix = /([kmKM])$/.exec(s);
  if (suffix) {
    mult = suffix[1].toLowerCase() === "k" ? 1000n : 1000000n;
    s = s.slice(0, -1);
  }
  const hasDot = s.includes(".");
  const commas = (s.match(/,/g) ?? []).length;
  if (hasDot && commas) {
    // the separator that comes last is the decimal one
    if (s.lastIndexOf(",") > s.lastIndexOf(".")) {
      s = s.replace(/\./g, "").replace(",", ".");
    } else {
      s = s.replace(/,/g, "");
    }
  } else if (commas === 1) {
    s = /^[+-]?\d{1,3},\d{3}$/.test(s) ? s.replace(",", "") : s.replace(",", ".");
  } else if (commas > 1) {
    s = s.replace(/,/g, "");
  }
  if (!/^[+-]?(\d+\.?\d*|\.\d+)$/.test(s)) {
    return null;
  }
  return str(parse(s) * mult);
}

/** parsePercent reads "60", "60%", "33,3" as a share 0..1 ("0.6"). */
export function parsePercent(input: string): string | null {
  const t = parseTyped(input.replace(/%\s*$/, ""));
  if (t === null) {
    return null;
  }
  return str(divUnits(parse(t), parse("100")));
}

// ---- splitting ----

/** shareAmount: total × share rounded to the currency's places. */
export function shareAmount(total: string, share: string, places: number): string {
  return str(roundUnits(mulUnits(parse(total), parse(share)), places));
}

/** sharesToAmounts divides total by shares (0..1 each, summing to 1): each
 *  part is rounded to places and the last part takes the remainder, so the
 *  parts add up to total exactly. */
export function sharesToAmounts(total: string, shares: readonly string[], places: number): string[] {
  if (shares.length === 0) {
    return [];
  }
  const t = parse(total);
  const out: Units[] = shares.map((s) => roundUnits(mulUnits(t, parse(s)), places));
  const others = out.slice(0, -1).reduce((a, b) => a + b, 0n);
  out[out.length - 1] = t - others;
  return out.map(str);
}

/** remainder: what is left of total after the parts. */
export function remainder(total: string, parts: readonly (string | null | undefined)[]): string {
  return str(parse(total) - sumUnits(parts));
}

/** withRemainderLast replaces the last part with what is left of total
 *  after the others. */
export function withRemainderLast(total: string, parts: readonly string[]): string[] {
  if (parts.length === 0) {
    return [];
  }
  const others = sumUnits(parts.slice(0, -1));
  return [...parts.slice(0, -1), str(parse(total) - others)];
}

/** shareOf: part / total as a share 0..1. */
export function shareOf(part: string, total: string): string {
  return str(divUnits(parse(part), parse(total)));
}

/** convert: amount × rate rounded to places (a payment in the entity's
 *  currency or USD from its rate). */
export function convert(amount: string, rate: string, places: number): string {
  return str(roundUnits(mulUnits(parse(amount), parse(rate)), places));
}
