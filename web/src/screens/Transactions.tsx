// Transactions: every line in the kit's virtualised table. The filters live
// in the URL and run over the lines held in memory, so a change re-renders
// without a request; the footer sums the shown lines in USD and, for one
// entity, in its currency. Bulk actions set a category, a dimension or a
// template and confirm (administrators); an editor exports the view as CSV.
// /txns/{id} opens the line's panel over the list. The Chains and
// Transfers views sit beside the lines.

import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { DataTable, Icon, Modal, MultiSelect, OptionList, Select, Tabs, useToast, type Column, type FieldEnv, type Option, type Row, type SavedView } from "@kit";
import { downloadCsv } from "@kit-src/crm/csv";

import { api } from "../api";
import { money, plural } from "../fmt";
import { DimChips, DimPopover } from "../parts/pickers";
import { LoadView, PageHead } from "../parts/ui";
import { EMPTY_FILTER, filterFromQuery, filterToQuery, href, type TxnFilter } from "../routes";
import { undoTokens, useFin, useLoad, useWrite } from "../store";
import type { Txn } from "../types";
import { Chains } from "./Chains";
import { Transfers } from "./Transfers";
import { STATUS_LABEL, TxnPanel } from "./TxnPanel";
import { filterTxns, totals } from "./txnfilter";

const VIEWS_KEY = "aefin.txns.views";
const PAGE = 5000;

/** loadAllTxns reads every line in pages of 5000. */
export async function loadAllTxns(): Promise<Txn[]> {
  const out: Txn[] = [];
  for (let offset = 0; offset < 1_000_000; offset += PAGE) {
    const r = await api.txns({ limit: PAGE, offset });
    out.push(...r.items);
    if (r.items.length < PAGE || out.length >= r.total) break;
  }
  return out;
}

export function Transactions() {
  const { route, navigate, entity } = useFin();
  const f = useMemo(() => filterFromQuery(route.query), [route.query]);
  const setView = (v: string) => navigate(href("/txns", { entity: entity || undefined, view: v === "lines" ? undefined : v }));
  return (
    <div className="fin-page fin-txns">
      <PageHead title="Transactions">
        <Tabs
          label="Views"
          value={f.view}
          onChange={setView}
          items={[
            { id: "lines", label: "Lines" },
            { id: "chains", label: "Chains" },
            { id: "transfers", label: "Transfers" },
          ]}
        />
      </PageHead>
      {f.view === "chains" ? <Chains /> : f.view === "transfers" ? <Transfers /> : <Lines filter={f} />}
    </div>
  );
}

function useHeight(offset: number): number {
  const [h, setH] = useState(() => (typeof window === "undefined" ? 600 : Math.max(320, window.innerHeight - offset)));
  useEffect(() => {
    const on = () => setH(Math.max(320, window.innerHeight - offset));
    window.addEventListener("resize", on);
    return () => window.removeEventListener("resize", on);
  }, [offset]);
  return h;
}

function readViews(columns: Column[]): SavedView[] {
  const def: SavedView = {
    id: "all",
    name: "All lines",
    shared: true,
    isDefault: true,
    columns: columns.filter((c) => !["vs", "usd_rate", "entity"].includes(c.key)).map((c) => ({ key: c.key, width: c.width ?? 140 })),
    filters: [],
    sorts: [{ field: "date", dir: "desc" }],
  };
  try {
    const s = window.localStorage.getItem(VIEWS_KEY);
    const v = s ? (JSON.parse(s) as SavedView[]) : null;
    return v?.length ? v : [def];
  } catch {
    return [def];
  }
}

function Lines({ filter }: { filter: TxnFilter }) {
  const { tick } = useFin();
  const load = useLoad(loadAllTxns, [tick]);
  return <LoadView load={load}>{(all) => <LinesTable all={all} filter={filter} setAll={load.set} />}</LoadView>;
}

function LinesTable({ all, filter, setAll }: { all: Txn[]; filter: TxnFilter; setAll: (fn: (t: Txn[]) => Txn[]) => void }) {
  const { look, meta, entity, navigate, route, canWrite, canAdmin, today } = useFin();
  const write = useWrite();
  const { toast, change } = useToast();
  const height = useHeight(260);

  const setFilter = (next: TxnFilter) => navigate(href("/txns", { entity: entity || undefined, ...filterToQuery(next) }), { replace: true });
  const patch = (p: Partial<TxnFilter>) => setFilter({ ...filter, ...p });

  const shown = useMemo(() => filterTxns(all, filter, entity, meta.categories), [all, filter, entity, meta.categories]);
  const sums = useMemo(() => totals(shown), [shown]);

  const accountOptions: Option[] = useMemo(() => meta.accounts.filter((a) => !entity || a.entity === entity).map((a) => ({ value: a.id, label: a.name, hint: `${look.entityName(a.entity)} · ${a.currency}` })), [meta.accounts, entity, look]);
  const columns: Column[] = useMemo(
    () => [
      { key: "date", label: "Date", type: "date", width: 104, readOnly: true },
      { key: "entity", label: "Entity", type: "select", options: meta.entities.map((e) => ({ value: e.id, label: e.name, color: "gray" })), width: 140, readOnly: true },
      { key: "account", label: "Account", type: "select", options: meta.accounts.map((a) => ({ value: a.id, label: a.name, color: "gray" })), width: 150, readOnly: true },
      { key: "counterparty", label: "Counterparty", type: "text", width: 200, readOnly: true },
      { key: "description", label: "Description", type: "text", width: 260, readOnly: true },
      { key: "amount", label: "Amount", type: "money", width: 130, readOnly: true },
      { key: "usd", label: "USD", type: "money", width: 120, readOnly: true },
      { key: "category", label: "Category", type: "select", options: look.categoryOptions.map((o) => ({ ...o, label: o.label.trim() })), width: 200, readOnly: !canWrite, readOnlyHint: canWrite ? undefined : "Only editors change categories." },
      { key: "status", label: "Status", type: "select", options: Object.entries(STATUS_LABEL).map(([value, label]) => ({ value, label, color: value === "confirmed" ? "green" : value === "suggested" ? "blue" : "gray" })), width: 110, readOnly: true },
      { key: "dims", label: "Dimensions", type: "text", width: 200, readOnly: true },
      { key: "vs", label: "VS", type: "text", width: 100, readOnly: true },
    ],
    [meta.entities, meta.accounts, look, canWrite],
  );
  const [views, setViews] = useState<SavedView[]>(() => readViews(columns));
  const [active, setActive] = useState(views[0]?.id ?? "all");
  useEffect(() => {
    try {
      window.localStorage.setItem(VIEWS_KEY, JSON.stringify(views));
    } catch {
      // views stay for the session
    }
  }, [views]);

  const rows: Row[] = useMemo(
    () =>
      shown.map((t) => ({
        id: t.id,
        values: {
          date: t.date,
          entity: t.entity,
          account: t.account,
          counterparty: t.counterparty || look.counterparty.get(t.counterparty_id ?? "")?.name || "",
          description: t.description ?? "",
          amount: { amount: Number(t.amount), currency: t.currency },
          usd: { amount: Number(t.usd_amount), currency: "USD" },
          category: t.splits.length > 1 ? null : (t.splits[0]?.category ?? null),
          status: t.status,
          dims: t.splits
            .flatMap((s) => Object.entries(s.dims ?? {}).map(([k, v]) => look.dimName(k, v)))
            .filter((x, i, a) => a.indexOf(x) === i)
            .join(", "),
          vs: t.vs ?? "",
        },
      })),
    [shown, look],
  );
  const byId = useMemo(() => new Map(all.map((t) => [t.id, t])), [all]);
  const [order, setOrder] = useState<string[]>([]);
  const replace = useCallback((t: Txn) => setAll((list) => list.map((x) => (x.id === t.id ? t : x))), [setAll]);

  const env: FieldEnv = useMemo(() => ({ today, currency: "USD", records: [] }), [today]);

  const onCellChange = (id: string, key: string, value: unknown) => {
    const t = byId.get(id);
    if (!t || key !== "category") return;
    if (t.splits.length > 1) return Promise.reject(new Error("This line is split; change its parts in the panel."));
    const splits = [{ ...(t.splits[0] ?? {}), amount: t.amount, category: String(value ?? "") }];
    return new Promise<void>((resolve, reject) => {
      void write({
        label: `Category set to ${look.catName(String(value ?? ""))}`,
        apply: () => replace({ ...t, splits }),
        rollback: () => replace(t),
        call: () => api.putTxn(t.id, { version: t.version, splits }),
        onDone: (r) => {
          replace(r.txn);
          resolve();
        },
        toast: false,
      }).then((r) => r === undefined && reject(new Error("The category was not saved.")));
    });
  };

  // ---- bulk ----
  const [bulk, setBulk] = useState<{ kind: "category" | "dim" | "template"; ids: string[] } | null>(null);
  const runBulk = async (ids: string[], label: string, each: (t: Txn) => Promise<{ undo: string; txn: Txn }>) => {
    const list = ids.map((id) => byId.get(id)).filter((t): t is Txn => !!t);
    const tokens: string[] = [];
    let failed = 0;
    for (const t of list) {
      try {
        const r = await each(t);
        tokens.push(r.undo);
        replace(r.txn);
      } catch {
        failed++;
      }
    }
    if (tokens.length) change(`${label}: ${plural(tokens.length, "line")}`, async () => {
      await undoTokens(tokens);
      setAll((l) => l);
      const fresh = await loadAllTxns();
      setAll(() => fresh);
    });
    if (failed) toast({ text: `${plural(failed, "line")} did not change: a closed month, or someone changed them meanwhile.`, tone: "error" });
  };
  const bulkCategory = (ids: string[], cat: string) =>
    void runBulk(ids, `Category ${look.catName(cat)}`, (t) => api.putTxn(t.id, { version: t.version, splits: t.splits.length > 1 ? t.splits.map((s) => ({ ...s, category: cat })) : [{ ...(t.splits[0] ?? {}), amount: t.amount, category: cat }] }));
  const bulkDim = (ids: string[], kind: string, value: string) =>
    void runBulk(ids, `${look.dim.get(kind)?.name ?? kind} ${look.dimName(kind, value)}`, (t) =>
      api.putTxn(t.id, { version: t.version, splits: (t.splits.length ? t.splits : [{ amount: t.amount, category: "" }]).map((s) => ({ ...s, dims: { ...(s.dims ?? {}), [kind]: value } })) }),
    );
  const bulkTemplate = (ids: string[], tpl: string) => void runBulk(ids, `Template ${look.template.get(tpl)?.name ?? ""}`, (t) => api.applyTemplate(t.id, t.version, tpl));
  const bulkConfirm = (ids: string[]) => {
    const list = ids.map((id) => byId.get(id)).filter((t): t is Txn => !!t && t.status !== "confirmed");
    const missing = list.filter((t) => t.splits.some((s) => !s.category) || !t.splits.length);
    if (missing.length) {
      toast({ text: `Set a category first: ${plural(missing.length, "line has", "lines have")} none.`, tone: "error" });
      return;
    }
    void write({
      label: `${plural(list.length, "line")} confirmed`,
      apply: () => setAll((all2) => all2.map((t) => (list.some((x) => x.id === t.id) ? { ...t, status: "confirmed" } : t))),
      rollback: () => setAll((all2) => all2.map((t) => list.find((x) => x.id === t.id) ?? t)),
      call: () => api.confirm(list.map((t) => ({ id: t.id, version: t.version, splits: t.splits }))),
      onDone: (r) => setAll((all2) => all2.map((t) => r.txns.find((x) => x.id === t.id) ?? t)),
      onUndone: () => void loadAllTxns().then((fresh) => setAll(() => fresh)),
    });
  };

  const exportCsv = () => {
    const ent = sums.entityId ? look.entity.get(sums.entityId) : null;
    const head = ["Date", "Entity", "Account", "Counterparty", "Description", "Amount", "Currency", ...(ent ? [`Amount ${ent.currency}`] : []), "USD", "Category", "Dimensions", "Status", "VS", "Reference", "Id"];
    const body = shown.map((t) => [
      t.date,
      look.entityName(t.entity),
      look.accountName(t.account),
      t.counterparty ?? "",
      t.description ?? "",
      t.amount,
      t.currency,
      ...(ent ? [t.entity_amount] : []),
      t.usd_amount,
      t.splits.map((s) => look.catLabel(s.category)).join(" + "),
      t.splits.flatMap((s) => Object.entries(s.dims ?? {}).map(([k, v]) => `${k}: ${look.dimName(k, v)}`)).join("; "),
      STATUS_LABEL[t.status] ?? t.status,
      t.vs ?? "",
      t.reference ?? "",
      t.id,
    ]);
    downloadCsv(`transactions${filter.from ? `_${filter.from}` : ""}${filter.to ? `_${filter.to}` : ""}.csv`, [head, ...body], { separator: "," });
  };

  const openId = route.id;
  const openIdx = openId ? order.indexOf(openId) : -1;
  const go = (id: string) => navigate(href(`/txns/${encodeURIComponent(id)}`, route.query));
  const ent = sums.entityId ? look.entity.get(sums.entityId) : null;

  return (
    <>
      <FilterRow filter={filter} patch={patch} reset={() => setFilter({ ...EMPTY_FILTER })} accountOptions={accountOptions} />
      <DataTable
        noun={["line", "lines"]}
        icon="money"
        columns={columns}
        rows={rows}
        env={env}
        views={views}
        activeView={active}
        onActiveViewChange={setActive}
        onViewsChange={setViews}
        onCellChange={onCellChange as never}
        pinned="date"
        openRow={openId}
        onOpen={(id) => go(id)}
        onShownChange={setOrder}
        height={height}
        summaryText={(r) => `${plural(r.length, "line")} · ${money(sums.usd, "USD")}${ent && sums.entity !== null && ent.currency !== "USD" ? ` · ${money(sums.entity, ent.currency)}` : ""}`}
        toolbarEnd={
          canWrite ? (
            <button type="button" className="ui-btn ui-btn-small ui-btn-ghost" onClick={exportCsv} title="Export the shown lines as CSV">
              <Icon name="arrow-down" size={14} /> CSV
            </button>
          ) : undefined
        }
        bulkActions={
          canWrite
            ? [
                { id: "cat", label: "Set category", icon: "tag", run: (ids) => setBulk({ kind: "category", ids }) },
                { id: "dim", label: "Set dimension", icon: "people", run: (ids) => setBulk({ kind: "dim", ids }) },
                ...(meta.templates.length ? [{ id: "tpl", label: "Apply template", icon: "split" as const, run: (ids: string[]) => setBulk({ kind: "template", ids }) }] : []),
                ...(canAdmin ? [{ id: "confirm", label: "Confirm", icon: "check" as const, run: bulkConfirm }] : []),
              ]
            : undefined
        }
      />
      <Modal open={bulk?.kind === "category"} onClose={() => setBulk(null)} title={`Set the category of ${plural(bulk?.ids.length ?? 0, "line")}`}>
        <OptionList
          options={look.categoryOptions}
          selected={[]}
          onPick={(id) => {
            if (bulk) bulkCategory(bulk.ids, id);
            setBulk(null);
          }}
          onClose={() => setBulk(null)}
          label="Category"
        />
      </Modal>
      <Modal open={bulk?.kind === "template"} onClose={() => setBulk(null)} title={`Apply a template to ${plural(bulk?.ids.length ?? 0, "line")}`}>
        <OptionList
          options={meta.templates.map((t) => ({ value: t.id, label: t.name }))}
          selected={[]}
          onPick={(id) => {
            if (bulk) bulkTemplate(bulk.ids, id);
            setBulk(null);
          }}
          onClose={() => setBulk(null)}
          label="Template"
        />
      </Modal>
      <Modal open={bulk?.kind === "dim"} onClose={() => setBulk(null)} title={`Set a dimension of ${plural(bulk?.ids.length ?? 0, "line")}`}>
        <BulkDim
          onPick={(kind, v) => {
            if (bulk) bulkDim(bulk.ids, kind, v);
            setBulk(null);
          }}
        />
      </Modal>
      {openId && (
        <TxnPanel
          id={openId}
          onClose={() => navigate(href("/txns", route.query))}
          onPrev={openIdx > 0 ? () => go(order[openIdx - 1]) : undefined}
          onNext={openIdx >= 0 && openIdx < order.length - 1 ? () => go(order[openIdx + 1]) : undefined}
          position={openIdx >= 0 ? `${openIdx + 1} of ${order.length}` : undefined}
          onChanged={replace}
        />
      )}
    </>
  );
}

/** BulkDim: the dimension, then its value, inside the bulk dialog. */
function BulkDim({ onPick }: { onPick: (kind: string, value: string) => void }) {
  const { meta } = useFin();
  const [kind, setKind] = useState<string | null>(null);
  const dim = meta.dims.find((x) => x.id === kind);
  return dim ? (
    <OptionList key={dim.id} options={dim.values.filter((v) => !v.archived).map((v) => ({ value: v.id, label: v.name }))} selected={[]} onPick={(v) => onPick(dim.id, v)} onClose={() => setKind(null)} label={dim.name} />
  ) : (
    <OptionList options={meta.dims.map((x) => ({ value: x.id, label: x.name }))} selected={[]} onPick={setKind} onClose={() => undefined} label="Dimension" />
  );
}

function FilterRow({ filter, patch, reset, accountOptions }: { filter: TxnFilter; patch: (p: Partial<TxnFilter>) => void; reset: () => void; accountOptions: Option[] }) {
  const { look, meta } = useFin();
  const dimBtn = useRef<HTMLButtonElement>(null);
  const [dimOpen, setDimOpen] = useState(false);
  const [q, setQ] = useState(filter.q);
  useEffect(() => setQ(filter.q), [filter.q]);
  useEffect(() => {
    if (q === filter.q) return;
    const t = window.setTimeout(() => patch({ q }), 150);
    return () => window.clearTimeout(t);
  }, [q]);
  const any = JSON.stringify({ ...filter, view: "lines" }) !== JSON.stringify(EMPTY_FILTER);
  const cps: Option[] = meta.counterparties.map((c) => ({ value: c.id, label: c.name }));
  return (
    <div className="fin-filters" role="group" aria-label="Filters">
      <input className="ui-input ui-input-small fin-search" type="search" aria-label="Find in counterparty, description, reference" placeholder="Find…" value={q} onChange={(e) => setQ(e.target.value)} />
      <MultiSelect options={accountOptions} value={filter.accounts} onChange={(v) => patch({ accounts: v })} label="Accounts" placeholder="Accounts" />
      <span className="fin-range">
        <input type="month" className="ui-input ui-input-small" aria-label="From month" value={filter.from} onChange={(e) => patch({ from: e.target.value })} />
        <span aria-hidden="true">–</span>
        <input type="month" className="ui-input ui-input-small" aria-label="To month" value={filter.to} onChange={(e) => patch({ to: e.target.value })} />
      </span>
      <select className="ui-input ui-input-small" aria-label="Status" value={filter.status} onChange={(e) => patch({ status: e.target.value })}>
        <option value="">Any status</option>
        <option value="unconfirmed">Not confirmed</option>
        <option value="confirmed">Confirmed</option>
        <option value="suggested">Suggested</option>
        <option value="new">New</option>
      </select>
      <MultiSelect options={[{ value: "none", label: "No category", color: "gray" }, ...look.categoryOptions.map((o) => ({ ...o, label: o.label.trim() }))]} value={filter.categories} onChange={(v) => patch({ categories: v })} label="Categories" placeholder="Categories" />
      <Select options={cps} value={filter.counterparty || null} onChange={(v) => patch({ counterparty: v ?? "" })} label="Counterparty" placeholder="Counterparty" clearable />
      <span className="fin-range">
        <input className="ui-input ui-input-small fin-amt-input" inputMode="decimal" aria-label="Smallest amount" placeholder="Min" value={filter.min} onChange={(e) => patch({ min: e.target.value })} />
        <span aria-hidden="true">–</span>
        <input className="ui-input ui-input-small fin-amt-input" inputMode="decimal" aria-label="Largest amount" placeholder="Max" value={filter.max} onChange={(e) => patch({ max: e.target.value })} />
      </span>
      <DimChips
        dims={filter.dims}
        onRemove={(k) => {
          const dims = { ...filter.dims };
          delete dims[k];
          patch({ dims });
        }}
      />
      <button ref={dimBtn} type="button" className="ui-btn ui-btn-small ui-btn-ghost" onClick={() => setDimOpen(true)}>
        <Icon name="plus" size={12} /> Dimension
      </button>
      <DimPopover anchor={dimBtn} open={dimOpen} onClose={() => setDimOpen(false)} onPick={(k, v) => patch({ dims: { ...filter.dims, [k]: v } })} />
      {any && (
        <button type="button" className="ui-link-btn" onClick={reset}>
          Clear filters
        </button>
      )}
    </div>
  );
}

