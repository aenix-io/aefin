// Categories and dimensions. The category tree is edited in place: rename,
// kind, cash-flow class, payroll mark, archive; Alt+arrows move a category
// among its siblings and in or out of a parent; the tree saves in one go.
// Dimensions list their values, each with an optional CRM company, deal
// and team.

import { useMemo, useState } from "react";

import { Icon, IconButton, Kbd, Segmented, useUnsavedChanges } from "@kit";

import { api } from "../../api";
import { flattenTree, KIND_LABEL } from "../../cats";
import { useFin, useWrite } from "../../store";
import type { Category, DimKind, DimValue } from "../../types";
import { slug, SectionHead } from "./common";
import { add, indent, move, outdent, uniqueId } from "./cattree";
import { CrmPicker } from "./CrmPicker";

const CASH_CLASS: Record<string, string> = { operating: "Operating", investing: "Investing", financing: "Financing", transfer: "Transfer" };

export function Categories() {
  const { meta, canAdmin, reloadMeta } = useFin();
  const write = useWrite();
  const [list, setList] = useState<Category[]>(meta.categories);
  const [base, setBase] = useState(meta.categories);
  if (base !== meta.categories && JSON.stringify(base) !== JSON.stringify(meta.categories)) {
    setBase(meta.categories);
    setList(meta.categories);
  }
  const [archived, setArchived] = useState(false);
  const [focus, setFocus] = useState<string | null>(null);
  const dirty = JSON.stringify(list) !== JSON.stringify(meta.categories);
  const save = () =>
    write({
      label: "Categories saved",
      call: () => api.saveCategories(list, meta.version),
      onDone: () => void reloadMeta(),
      onUndone: () => void reloadMeta(),
      reapply: async () => {
        await reloadMeta();
      },
    }).then((r) => r !== undefined);
  useUnsavedChanges(dirty, { label: "the categories", save, discard: () => setList(meta.categories) });
  const nodes = useMemo(() => flattenTree(list).filter((n) => archived || !n.cat.archived), [list, archived]);
  const set = (id: string, p: Partial<Category>) => setList((l) => l.map((c) => (c.id === id ? { ...c, ...p } : c)));
  const key = (e: React.KeyboardEvent, id: string) => {
    if (!e.altKey) return;
    const op = e.key === "ArrowUp" ? (l: Category[]) => move(l, id, -1) : e.key === "ArrowDown" ? (l: Category[]) => move(l, id, 1) : e.key === "ArrowRight" ? (l: Category[]) => indent(l, id) : e.key === "ArrowLeft" ? (l: Category[]) => outdent(l, id) : null;
    if (!op) return;
    e.preventDefault();
    setList(op);
    window.setTimeout(() => document.querySelector<HTMLInputElement>(`[data-cat="${CSS.escape(id)}"]`)?.focus(), 0);
  };
  const addUnder = (parent: string) => {
    const id = uniqueId(list, slug("New category"));
    setList((l) => add(l, { id, name: "New category", parent, kind: l.find((c) => c.id === parent)?.kind ?? "expense", cash_class: "operating" }));
    setFocus(id);
  };
  return (
    <>
      <SectionHead title="Categories">
        <label className="fin-check-field">
          <input type="checkbox" checked={archived} onChange={(e) => setArchived(e.target.checked)} /> Show archived
        </label>
        {canAdmin && (
          <>
            <button type="button" className="ui-btn ui-btn-small" onClick={() => addUnder("")}>
              <Icon name="plus" size={14} /> Top-level category
            </button>
            <button type="button" className="ui-btn ui-btn-small ui-btn-ghost" disabled={!dirty} onClick={() => setList(meta.categories)}>
              Discard
            </button>
            <button type="button" className="ui-btn ui-btn-small ui-btn-primary" disabled={!dirty} onClick={() => void save()}>
              Save the categories
            </button>
          </>
        )}
      </SectionHead>
      {canAdmin && (
        <p className="ui-faint fin-pad">
          <Kbd keys="alt+up" /> <Kbd keys="alt+down" /> move among siblings · <Kbd keys="alt+right" /> into the category above · <Kbd keys="alt+left" /> out of the parent
        </p>
      )}
      <table className="fin-table fin-table-list fin-cat-tree">
        <thead>
          <tr>
            <th scope="col">Name</th>
            <th scope="col">Kind</th>
            <th scope="col">Cash flow</th>
            <th scope="col">Payroll</th>
            <th scope="col">
              <span className="ui-visually-hidden">Actions</span>
            </th>
          </tr>
        </thead>
        <tbody>
          {nodes.map(({ cat: c, depth }) => (
            <tr key={c.id} className={c.archived ? "fin-row-dim" : undefined}>
              <th scope="row" style={{ paddingLeft: `calc(var(--s-3) + ${depth} * 20px)` }}>
                <input
                  className="ui-input ui-input-small fin-cat-name"
                  data-cat={c.id}
                  aria-label={`Name of ${c.name}`}
                  value={c.name}
                  disabled={!canAdmin}
                  autoFocus={focus === c.id}
                  onFocus={(e) => focus === c.id && e.target.select()}
                  onChange={(e) => set(c.id, { name: e.target.value })}
                  onKeyDown={(e) => key(e, c.id)}
                />
              </th>
              <td>
                {c.parent ? (
                  <span className="ui-faint">{KIND_LABEL[c.kind] ?? c.kind}</span>
                ) : (
                  <select className="ui-input ui-input-small" aria-label={`Kind of ${c.name}`} value={c.kind} disabled={!canAdmin} onChange={(e) => setList((l) => l.map((x) => (x.id === c.id || isUnder(l, x, c.id) ? { ...x, kind: e.target.value } : x)))}>
                    {Object.entries(KIND_LABEL).map(([k, v]) => (
                      <option key={k} value={k}>
                        {v}
                      </option>
                    ))}
                  </select>
                )}
              </td>
              <td>
                <select className="ui-input ui-input-small" aria-label={`Cash flow class of ${c.name}`} value={c.cash_class ?? ""} disabled={!canAdmin} onChange={(e) => set(c.id, { cash_class: e.target.value })}>
                  <option value="">—</option>
                  {Object.entries(CASH_CLASS).map(([k, v]) => (
                    <option key={k} value={k}>
                      {v}
                    </option>
                  ))}
                </select>
              </td>
              <td>
                <input type="checkbox" aria-label={`${c.name} is payroll`} checked={!!c.payroll} disabled={!canAdmin} onChange={(e) => set(c.id, { payroll: e.target.checked })} />
              </td>
              <td className="fin-row-actions">
                {canAdmin && (
                  <>
                    <IconButton icon="plus" label={`Add a category under ${c.name}`} onClick={() => addUnder(c.id)} />
                    <IconButton icon={c.archived ? "undo" : "archive"} label={c.archived ? `Restore ${c.name}` : `Archive ${c.name}`} onClick={() => set(c.id, { archived: !c.archived })} />
                  </>
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </>
  );
}

function isUnder(list: readonly Category[], c: Category, root: string): boolean {
  let p = c.parent;
  for (let i = 0; p && i < 20; i++) {
    if (p === root) return true;
    p = list.find((x) => x.id === p)?.parent;
  }
  return false;
}

export function Dims() {
  const { meta, canWrite, canAdmin, route, navigate } = useFin();
  const kind = route.query.kind && meta.dims.some((x) => x.id === route.query.kind) ? route.query.kind : meta.dims[0]?.id;
  const dim = meta.dims.find((x) => x.id === kind);
  return (
    <>
      <SectionHead title="Dimensions">
        {meta.dims.length > 1 && (
          <Segmented<string> label="Dimension" value={kind ?? ""} onChange={(v) => navigate(`/setup/dims?kind=${encodeURIComponent(v)}`, { replace: true })} items={meta.dims.map((x) => ({ id: x.id, label: x.name }))} />
        )}
      </SectionHead>
      {dim && <DimEditor key={dim.id + (dim.version ?? "")} dim={dim} canWrite={canWrite} canAdmin={canAdmin} />}
    </>
  );
}

function DimEditor({ dim, canWrite, canAdmin }: { dim: DimKind; canWrite: boolean; canAdmin: boolean }) {
  const { reloadMeta, meta } = useFin();
  const write = useWrite();
  const [d, setD] = useState<DimKind>(dim);
  const [archived, setArchived] = useState(false);
  const [name, setName] = useState("");
  const dirty = JSON.stringify(d) !== JSON.stringify(dim);
  const save = () =>
    write({ label: `${d.name} saved`, call: () => api.saveDim(d), onDone: () => void reloadMeta(), onUndone: () => void reloadMeta(), reapply: async (cur) => void (await api.saveDim({ ...d, version: (cur as DimKind).version })) }).then((r) => r !== undefined);
  useUnsavedChanges(dirty, { label: `the ${d.name} values`, save, discard: () => setD(dim) });
  const setV = (id: string, p: Partial<DimValue>) => setD((x) => ({ ...x, values: x.values.map((v) => (v.id === id ? { ...v, ...p } : v)) }));
  const teams = meta.dims.find((x) => x.id === "team")?.values ?? [];
  const crm = dim.id === "customer" || dim.id === "deal" || dim.id === "project";
  const shown = d.values.filter((v) => archived || !v.archived);
  const addValue = () => {
    const n = name.trim();
    if (!n) return;
    setName("");
    void write({ label: `${n} added to ${dim.name}`, call: () => api.addDimValue(dim.id, { id: slug(n), name: n }), onDone: () => void reloadMeta(), onUndone: () => void reloadMeta() });
  };
  return (
    <>
      <div className="fin-toolbar">
        <label className="fin-check-field">
          <input type="checkbox" checked={archived} onChange={(e) => setArchived(e.target.checked)} /> Show archived
        </label>
        <span className="ui-toolbar-gap" />
        {canWrite && (
          <form
            className="fin-inline-form"
            onSubmit={(e) => {
              e.preventDefault();
              addValue();
            }}
          >
            <input className="ui-input ui-input-small" placeholder={`New ${dim.name.toLowerCase()}`} aria-label={`New value of ${dim.name}`} value={name} onChange={(e) => setName(e.target.value)} />
            <button type="submit" className="ui-btn ui-btn-small" disabled={!name.trim()}>
              Add
            </button>
          </form>
        )}
        {canAdmin && (
          <button type="button" className="ui-btn ui-btn-small ui-btn-primary" disabled={!dirty} onClick={() => void save()}>
            Save
          </button>
        )}
      </div>
      {shown.length === 0 ? (
        <p className="ui-faint fin-pad">No values yet. Type a name above, or pick one while reviewing lines.</p>
      ) : (
        <table className="fin-table fin-table-list">
          <thead>
            <tr>
              <th scope="col">Name</th>
              {crm && <th scope="col">CRM company</th>}
              {dim.id === "person" && <th scope="col">Team</th>}
              <th scope="col">
                <span className="ui-visually-hidden">Actions</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {shown.map((v) => (
              <tr key={v.id} className={v.archived ? "fin-row-dim" : undefined}>
                <th scope="row">
                  <input className="ui-input ui-input-small" aria-label={`Name of ${v.name}`} value={v.name} disabled={!canAdmin} onChange={(e) => setV(v.id, { name: e.target.value })} />
                </th>
                {crm && (
                  <td>
                    <CrmPicker value={v.crm_company ?? ""} onChange={(id) => setV(v.id, { crm_company: id })} disabled={!canAdmin} />
                  </td>
                )}
                {dim.id === "person" && (
                  <td>
                    <select className="ui-input ui-input-small" aria-label={`Team of ${v.name}`} value={v.team ?? ""} disabled={!canAdmin} onChange={(e) => setV(v.id, { team: e.target.value })}>
                      <option value="">—</option>
                      {teams.map((t) => (
                        <option key={t.id} value={t.id}>
                          {t.name}
                        </option>
                      ))}
                    </select>
                  </td>
                )}
                <td className="fin-row-actions">{canAdmin && <IconButton icon={v.archived ? "undo" : "archive"} label={v.archived ? `Restore ${v.name}` : `Archive ${v.name}`} onClick={() => setV(v.id, { archived: !v.archived })} />}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </>
  );
}
