// The CRM of the platform, read with the visitor's own session: company
// search for linking dimension values and counterparties, and the won
// deals that become contracts. The CRM's address comes from the platform's
// section links; without one it is the same origin.

import type { AccessLink, CrmDeal } from "../../types";

/** crmBase: the origin of the CRM section, or "" for this origin. */
export function crmBase(links: readonly AccessLink[]): string {
  const l = links.find((x) => /crm|sales/i.test(x.id)) ?? links.find((x) => /crm|sales/i.test(x.label));
  if (!l) return "";
  try {
    return new URL(l.url, window.location.href).origin;
  } catch {
    return "";
  }
}

export interface CrmCompany {
  id: string;
  name: string;
  domain?: string;
}

async function getJSON<T>(url: string, signal?: AbortSignal): Promise<T> {
  const r = await fetch(url, { credentials: "include", signal, headers: { Accept: "application/json" } });
  if (!r.ok) throw new Error(r.status === 401 || r.status === 403 ? "The CRM did not let this account in." : `The CRM answered ${r.status}.`);
  return (await r.json()) as T;
}

export async function searchCompanies(base: string, q: string, signal?: AbortSignal): Promise<CrmCompany[]> {
  const page = await getJSON<{ items?: { id: string; name?: string; domain?: string; values?: Record<string, unknown> }[] } | { id: string; name: string }[]>(`${base}/api/crm/companies?q=${encodeURIComponent(q)}&limit=20`, signal);
  const items = Array.isArray(page) ? page : (page.items ?? []);
  return items.map((c) => {
    const x = c as { id: string; name?: string; domain?: string; values?: Record<string, unknown> };
    return { id: x.id, name: x.name ?? String(x.values?.name ?? x.id), domain: x.domain ?? (x.values?.domain as string | undefined) };
  });
}

interface DealView {
  id: string;
  title: string;
  company_id?: string;
  company_name?: string;
  amount?: number;
  currency?: string;
  won_at?: string;
  expected_close?: string;
  effective_probability?: number;
  mrr?: number;
}

/** toCrmDeal: a won deal of the CRM as the contract sync takes it. */
export function toCrmDeal(d: DealView, companies: ReadonlyMap<string, string>): CrmDeal {
  return {
    id: d.id,
    title: d.title,
    company_id: d.company_id ?? "",
    company_name: d.company_name ?? companies.get(d.company_id ?? "") ?? "",
    value: d.amount ?? 0,
    currency: d.currency ?? "USD",
    won_at: d.won_at ?? "",
    expected_close: d.expected_close,
    probability: d.effective_probability ?? 1,
    recurring_monthly: d.mrr || undefined,
  };
}

export async function wonDeals(base: string): Promise<CrmDeal[]> {
  const deals = await getJSON<DealView[] | { items: DealView[] }>(`${base}/api/crm/deals?status=won`);
  const list = Array.isArray(deals) ? deals : deals.items;
  return list.map((d) => toCrmDeal(d, new Map()));
}
