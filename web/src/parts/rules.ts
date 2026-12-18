// Rules in words, and the confidence and source of a suggestion. Pure.

import type { Lookup } from "../cats";
import { money } from "../fmt";
import type { Rule, Suggestion } from "../types";

const q = (s: string) => `“${s}”`;

/** conditionText: a rule's conditions as one phrase. */
export function conditionText(r: Rule, look: Lookup): string {
  const w = r.when ?? {};
  const parts: string[] = [];
  if (w.entity) parts.push(`the entity is ${look.entityName(w.entity)}`);
  if (w.account) parts.push(`the account is ${look.accountName(w.account)}`);
  if (w.counterparty_id) parts.push(`the counterparty is ${look.counterparty.get(w.counterparty_id)?.name ?? w.counterparty_id}`);
  if (w.counterparty) parts.push(`the counterparty contains ${q(w.counterparty)}`);
  if (w.counterparty_account) parts.push(`the counterparty's account is ${w.counterparty_account}`);
  if (w.description) parts.push(`the description contains ${q(w.description)}`);
  if (w.description_regex) parts.push(`the description matches ${q(w.description_regex)}`);
  if (w.currency) parts.push(`the currency is ${w.currency}`);
  if (w.direction === "in") parts.push("money comes in");
  if (w.direction === "out") parts.push("money goes out");
  if (w.amount_min && w.amount_max) parts.push(`the amount is from ${w.amount_min} to ${w.amount_max}`);
  else if (w.amount_min) parts.push(`the amount is at least ${w.amount_min}`);
  else if (w.amount_max) parts.push(`the amount is at most ${w.amount_max}`);
  return parts.length ? parts.join(" and ") : "any line";
}

/** actionText: what the rule sets. */
export function actionText(r: Rule, look: Lookup): string {
  const t = r.then ?? {};
  const parts: string[] = [];
  if (t.template) parts.push(`split by ${look.template.get(t.template)?.name ?? "a template"}`);
  if (t.category) parts.push(look.catLabel(t.category));
  for (const [k, v] of Object.entries(t.dims ?? {})) {
    if (v) parts.push(`${look.dim.get(k)?.name ?? k}: ${look.dimName(k, v)}`);
  }
  if (t.counterparty_id) parts.push(`counterparty ${look.counterparty.get(t.counterparty_id)?.name ?? t.counterparty_id}`);
  return parts.join(", ") || "nothing";
}

/** ruleText: "When the counterparty contains “Hetzner” → Operations ›
 *  Hosting". */
export function ruleText(r: Rule, look: Lookup): string {
  return `When ${conditionText(r, look)} → ${actionText(r, look)}`;
}

export const SOURCE_LABEL: Record<string, string> = {
  rule: "Rule",
  manual: "Set by hand",
  history: "Like a past line",
  template: "Template",
  claude: "Claude",
  pair: "Transfer pair",
  invoice: "Invoice",
};

/** sourceText: where a suggestion came from, with the rule's name. */
export function sourceText(s: Suggestion | undefined, rules: ReadonlyMap<string, Rule>): string {
  if (!s) return "No suggestion";
  const base = SOURCE_LABEL[s.source] ?? s.source;
  if (s.source === "rule" && s.rule) {
    return `${base}: ${rules.get(s.rule)?.name ?? s.rule}`;
  }
  return base;
}

/** confidenceText: "92%". */
export function confidenceText(c: number | undefined): string {
  if (c === undefined || c === null) return "";
  return `${Math.round(c * 100)}%`;
}

/** confidenceTone: high, middle or low (the badge colour). */
export function confidenceTone(c: number | undefined): "success" | "warning" | "danger" | "neutral" {
  if (c === undefined) return "neutral";
  if (c >= 0.9) return "success";
  if (c >= 0.7) return "warning";
  return "danger";
}

/** amountWords: an amount bound in words for the rule form. */
export function boundText(v: string | null | undefined, currency: string): string {
  return v ? money(v, currency) : "";
}
