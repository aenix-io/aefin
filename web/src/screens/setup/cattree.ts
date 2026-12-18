// Category tree edits as pure functions over the flat list: move among
// siblings, indent under the previous sibling, outdent to the parent's
// level, add. After each edit the order numbers follow the tree.

import type { Category } from "../../types";

function siblings(list: readonly Category[], parent: string): Category[] {
  return list.filter((c) => (c.parent ?? "") === parent).sort((a, b) => (a.order ?? 0) - (b.order ?? 0));
}

/** renumber: order = position in a depth-first walk of the tree. */
export function renumber(list: readonly Category[]): Category[] {
  const out: Category[] = [];
  const walk = (parent: string) => {
    for (const c of siblings(list, parent)) {
      out.push({ ...c, order: out.length + 1 });
      walk(c.id);
    }
  };
  walk("");
  // orphans (a parent missing) keep their place at the end
  for (const c of list) if (!out.some((x) => x.id === c.id)) out.push({ ...c, order: out.length + 1 });
  return out;
}

/** move: one step up (-1) or down (+1) among the siblings. */
export function move(list: readonly Category[], id: string, dir: -1 | 1): Category[] {
  const c = list.find((x) => x.id === id);
  if (!c) return [...list];
  const sib = siblings(list, c.parent ?? "");
  const i = sib.findIndex((x) => x.id === id);
  const j = i + dir;
  if (j < 0 || j >= sib.length) return [...list];
  const a = sib[i].order ?? 0;
  const b = sib[j].order ?? 0;
  return renumber(list.map((x) => (x.id === sib[i].id ? { ...x, order: b } : x.id === sib[j].id ? { ...x, order: a } : x)));
}

/** indent: becomes the last child of the sibling above, taking its kind. */
export function indent(list: readonly Category[], id: string): Category[] {
  const c = list.find((x) => x.id === id);
  if (!c) return [...list];
  const sib = siblings(list, c.parent ?? "");
  const i = sib.findIndex((x) => x.id === id);
  if (i <= 0) return [...list];
  const parent = sib[i - 1];
  const last = siblings(list, parent.id).at(-1);
  return renumber(list.map((x) => (x.id === id ? { ...x, parent: parent.id, kind: parent.kind, order: (last?.order ?? parent.order ?? 0) + 0.5 } : x)));
}

/** outdent: moves up to its parent's level, right after the parent. */
export function outdent(list: readonly Category[], id: string): Category[] {
  const c = list.find((x) => x.id === id);
  if (!c?.parent) return [...list];
  const parent = list.find((x) => x.id === c.parent);
  return renumber(list.map((x) => (x.id === id ? { ...x, parent: parent?.parent ?? "", order: (parent?.order ?? 0) + 0.5 } : x)));
}

/** add: a new category under a parent (or at the top), after its siblings. */
export function add(list: readonly Category[], c: Category): Category[] {
  const sib = siblings(list, c.parent ?? "");
  const parent = list.find((x) => x.id === c.parent);
  const kind = parent?.kind ?? c.kind;
  const after = sib.length ? (sib.at(-1)?.order ?? 0) : (parent?.order ?? 0);
  return renumber([...list, { ...c, kind, order: after + 0.5 }]);
}

/** uniqueId: an id not yet in the list, from a name. */
export function uniqueId(list: readonly Category[], base: string): string {
  const root = base || "category";
  let id = root;
  for (let n = 2; list.some((c) => c.id === id); n++) id = `${root}-${n}`;
  return id;
}
