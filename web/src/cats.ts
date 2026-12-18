// The category tree: order, depth, paths and descendants, plus the lookups
// every screen needs from /api/meta. Pure.

import type { Option } from "@kit";

import type { Account, Category, Counterparty, DimKind, Entity, Meta, Template } from "./types";

export interface TreeNode {
  cat: Category;
  depth: number;
  /** leaf: no children that are not archived. */
  leaf: boolean;
}

/** flattenTree orders categories depth-first by (order, name); a category
 *  whose parent is missing becomes a root. */
export function flattenTree(categories: readonly Category[], opts: { archived?: boolean } = {}): TreeNode[] {
  const ids = new Set(categories.map((c) => c.id));
  const kids = new Map<string, Category[]>();
  for (const c of categories) {
    if (c.archived && !opts.archived) {
      continue;
    }
    const p = c.parent && ids.has(c.parent) && c.parent !== c.id ? c.parent : "";
    const list = kids.get(p) ?? [];
    list.push(c);
    kids.set(p, list);
  }
  for (const list of kids.values()) {
    list.sort((a, b) => (a.order ?? 0) - (b.order ?? 0) || a.name.localeCompare(b.name));
  }
  const out: TreeNode[] = [];
  const seen = new Set<string>();
  const walk = (parent: string, depth: number) => {
    for (const c of kids.get(parent) ?? []) {
      if (seen.has(c.id)) {
        continue;
      }
      seen.add(c.id);
      out.push({ cat: c, depth, leaf: !(kids.get(c.id)?.length) });
      walk(c.id, depth + 1);
    }
  };
  walk("", 0);
  return out;
}

/** descendants: the id and every category under it. */
export function descendants(categories: readonly Category[], id: string): Set<string> {
  const out = new Set([id]);
  let grew = true;
  while (grew) {
    grew = false;
    for (const c of categories) {
      if (c.parent && out.has(c.parent) && !out.has(c.id)) {
        out.add(c.id);
        grew = true;
      }
    }
  }
  return out;
}

/** catPath: "Operations › Hosting". */
export function catPath(byId: ReadonlyMap<string, Category>, id: string | undefined): string {
  if (!id) {
    return "";
  }
  const names: string[] = [];
  let c = byId.get(id);
  let guard = 0;
  while (c && guard++ < 20) {
    names.unshift(c.name);
    c = c.parent ? byId.get(c.parent) : undefined;
  }
  return names.length ? names.join(" › ") : id;
}

export const KIND_HUE: Record<string, string> = {
  income: "green",
  cogs: "orange",
  expense: "blue",
  tax: "purple",
  transfer: "gray",
  finance: "teal",
  asset: "yellow",
  other: "gray",
};

export const KIND_LABEL: Record<string, string> = {
  income: "Income",
  cogs: "Cost of revenue",
  expense: "Expense",
  tax: "Tax",
  transfer: "Internal transfer",
  finance: "Financing",
  asset: "Asset",
  other: "Other",
};

/** Lookup: indexes of the meta lists. */
export interface Lookup {
  entity: Map<string, Entity>;
  account: Map<string, Account>;
  category: Map<string, Category>;
  counterparty: Map<string, Counterparty>;
  template: Map<string, Template>;
  dim: Map<string, DimKind>;
  dimValue: Map<string, Map<string, string>>;
  tree: TreeNode[];
  /** categoryOptions: the tree as options, children indented, for pickers. */
  categoryOptions: Option[];
  catName: (id: string | undefined) => string;
  catLabel: (id: string | undefined) => string;
  dimName: (kind: string, id: string | undefined) => string;
  accountName: (id: string | undefined) => string;
  entityName: (id: string | undefined) => string;
}

export function buildLookup(meta: Meta): Lookup {
  const category = new Map(meta.categories.map((c) => [c.id, c]));
  const tree = flattenTree(meta.categories);
  const dimValue = new Map(meta.dims.map((d) => [d.id, new Map(d.values.map((v) => [v.id, v.name]))]));
  const account = new Map(meta.accounts.map((a) => [a.id, a]));
  const entity = new Map(meta.entities.map((e) => [e.id, e]));
  return {
    entity,
    account,
    category,
    counterparty: new Map(meta.counterparties.map((c) => [c.id, c])),
    template: new Map(meta.templates.map((t) => [t.id, t])),
    dim: new Map(meta.dims.map((d) => [d.id, d])),
    dimValue,
    tree,
    categoryOptions: tree.map((n) => ({
      value: n.cat.id,
      label: `${"\u2003".repeat(n.depth)}${n.cat.name}`,
      color: KIND_HUE[n.cat.kind],
      hint: n.depth ? catPath(category, n.cat.parent) : KIND_LABEL[n.cat.kind],
    })),
    catName: (id) => (id ? (category.get(id)?.name ?? id) : ""),
    catLabel: (id) => catPath(category, id),
    dimName: (kind, id) => (id ? (dimValue.get(kind)?.get(id) ?? id) : ""),
    accountName: (id) => (id ? (account.get(id)?.name ?? id) : ""),
    entityName: (id) => (id ? (entity.get(id)?.name ?? id) : "All entities"),
  };
}

/** matchCategory: whether a category's name or path contains the query
 *  (case and accents folded). */
export function fold(s: string): string {
  return s
    .normalize("NFD")
    .replace(/[\u0300-\u036f]/g, "")
    .toLowerCase();
}
