// Plan: the budget of one entity and year as a grid of categories and
// months, in versions (approved, revised): pick a version, copy it into a
// new one, make one active. Cells are edited in place with the keyboard or
// pasted from a spreadsheet; row and column totals add up live; the fact
// can be shown under each plan figure; a CSV (pasted or a file) imports a
// whole plan and names the categories it did not know.

import { useEffect, useMemo, useRef, useState } from "react";

import { EmptyState, Icon, Modal, Select, Skeleton, useToast } from "@kit";

import { api, errorText } from "../api";
import { flattenTree } from "../cats";
import { plural } from "../fmt";
import { BudgetGrid } from "../parts/BudgetGrid";
import { cellsFromLines, changedLines, type Cells } from "../parts/grid";
import { LoadView, PageHead, Toggle } from "../parts/ui";
import { href } from "../routes";
import { useFin, useLoad, useWrite } from "../store";
import type { Budget, Txn } from "../types";
import { factCells, pickBudget } from "./plan";
import { loadAllTxns } from "./Transactions";

export function Plan() {
  const { route, meta, entity, today, navigate } = useFin();
  const id = route.id;
  const budgets = meta.budgets ?? [];
  const current = id ? budgets.find((b) => b.id === id) : null;
  const ent = current?.entity ?? (entity || meta.entities.find((e) => !e.archived)?.id || "");
  const year = current?.year ?? (Number(route.query.year) || Number(today.slice(0, 4)));

  useEffect(() => {
    if (!id && ent) {
      const b = pickBudget(budgets, ent, year);
      if (b) navigate(href(`/plan/${encodeURIComponent(b.id)}`, { entity: entity || undefined }), { replace: true });
    }
  }, [id, ent, year, budgets.length]);

  if (!ent) {
    return (
      <div className="fin-page">
        <PageHead title="Plan" />
        <EmptyState icon="calendar" text="Add an entity first; a plan belongs to one entity and year." primary={{ label: "Add an entity", run: () => navigate("/setup/entities") }} />
      </div>
    );
  }
  if (!id || !current) {
    return <NoBudget entity={ent} year={year} />;
  }
  return <BudgetScreen key={id} id={id} />;
}

function NoBudget({ entity, year }: { entity: string; year: number }) {
  const { look, canWrite, navigate, meta, entity: global } = useFin();
  const write = useWrite();
  const prev = pickBudget(meta.budgets ?? [], entity, year - 1);
  return (
    <div className="fin-page">
      <PageHead title="Plan" sub={`${look.entityName(entity)} · ${year}`}>
        <YearEntity entity={entity} year={year} />
      </PageHead>
      <EmptyState
        icon="calendar"
        text={`${look.entityName(entity)} has no plan for ${year} yet.`}
        primary={
          canWrite
            ? {
                label: `Make the ${year} plan`,
                run: () =>
                  void write({
                    label: `Plan for ${year} made`,
                    call: () => api.newBudget({ entity, year, name: "approved" }),
                    onDone: (r) => navigate(href(`/plan/${encodeURIComponent(r.budget.id)}`, { entity: global || undefined })),
                  }),
              }
            : undefined
        }
        secondary={
          canWrite && prev
            ? {
                label: `Copy ${year - 1}`,
                run: () => void write({ label: `Plan for ${year} copied from ${year - 1}`, call: () => api.newBudget({ entity, year, name: "approved", copy_from: prev.id }), onDone: (r) => navigate(href(`/plan/${encodeURIComponent(r.budget.id)}`, { entity: global || undefined })) }),
              }
            : undefined
        }
      />
    </div>
  );
}

function YearEntity({ entity, year }: { entity: string; year: number }) {
  const { meta, navigate, entity: global } = useFin();
  return (
    <span className="fin-inline-form">
      <select className="ui-input ui-input-small" aria-label="Entity" value={entity} onChange={(e) => navigate(href("/plan", { entity: e.target.value, year: String(year) }))}>
        {meta.entities
          .filter((e) => !e.archived)
          .map((e) => (
            <option key={e.id} value={e.id}>
              {e.name}
            </option>
          ))}
      </select>
      <select className="ui-input ui-input-small" aria-label="Year" value={year} onChange={(e) => navigate(href("/plan", { entity: global || entity, year: e.target.value }))}>
        {[year - 2, year - 1, year, year + 1, year + 2].map((y) => (
          <option key={y} value={y}>
            {y}
          </option>
        ))}
      </select>
    </span>
  );
}

function BudgetScreen({ id }: { id: string }) {
  const { tick } = useFin();
  const load = useLoad(() => api.budget(id), [id, tick]);
  return <div className="fin-page fin-plan">{<LoadView load={load}>{(b) => <BudgetEditor budget={b} reload={() => void load.reload()} />}</LoadView>}</div>;
}

function BudgetEditor({ budget, reload }: { budget: Budget; reload: () => void }) {
  const { meta, look, canWrite, navigate, entity: global, reloadMeta } = useFin();
  const write = useWrite();
  const { toast } = useToast();
  const [cells, setCells] = useState<Cells>(() => cellsFromLines(budget.lines, budget.year));
  const version = useRef(budget.version ?? "");
  const [showFact, setShowFact] = useState(false);
  const [fact, setFact] = useState<Cells | null>(null);
  const [copyName, setCopyName] = useState<string | null>(null);
  const [importing, setImporting] = useState(false);
  const ent = look.entity.get(budget.entity);
  const nodes = useMemo(() => flattenTree(meta.categories).filter((n) => n.cat.kind !== "transfer"), [meta.categories]);
  const months = useMemo(() => Array.from({ length: 12 }, (_, i) => `${budget.year}-${String(i + 1).padStart(2, "0")}`), [budget.year]);
  const versions = (meta.budgets ?? []).filter((b) => b.entity === budget.entity && b.year === budget.year);

  useEffect(() => {
    if (!showFact || fact) return;
    void loadAllTxns()
      .then((all: Txn[]) => setFact(factCells(all, budget.entity, budget.year)))
      .catch((e) => toast({ text: `The fact could not be loaded. ${errorText(e)}`, tone: "error" }));
  }, [showFact, fact, budget.entity, budget.year]);

  const change = (next: Cells, label: string) => {
    const before = cells;
    const lines = changedLines(before, next, budget.year);
    if (!lines.length) return;
    void write({
      label,
      apply: () => setCells(next),
      rollback: () => setCells(before),
      call: () => api.putBudget(budget.id, version.current, lines),
      onDone: (r) => {
        version.current = r.budget.version ?? version.current;
      },
      onUndone: reload,
      toast: false,
      reapply: async (cur) => {
        const r = await api.putBudget(budget.id, (cur as Budget).version ?? "", lines);
        version.current = r.budget.version ?? "";
        setCells(next);
      },
    });
  };

  return (
    <>
      <PageHead title="Plan" sub={`${look.entityName(budget.entity)} · ${budget.year} · ${ent?.currency ?? ""}`}>
        <YearEntity entity={budget.entity} year={budget.year} />
        <Select
          options={versions.map((v) => ({ value: v.id, label: v.active ? `${v.name} (active)` : v.name }))}
          value={budget.id}
          onChange={(v) => v && navigate(href(`/plan/${encodeURIComponent(v)}`, { entity: global || undefined }))}
          label="Version"
        />
      </PageHead>
      <div className="fin-toolbar">
        <Toggle checked={showFact} onChange={setShowFact} label="Fact beside plan" />
        <span className="ui-toolbar-gap" />
        {canWrite && !budget.active && (
          <button type="button" className="ui-btn ui-btn-small" onClick={() => void write({ label: `${budget.name} is the active plan`, call: () => api.activateBudget(budget.id), onDone: () => void reloadMeta(), onUndone: () => void reloadMeta() })}>
            Make active
          </button>
        )}
        {canWrite &&
          (copyName === null ? (
            <button type="button" className="ui-btn ui-btn-small" onClick={() => setCopyName("revised")}>
              <Icon name="copy" size={14} /> Copy as a new version
            </button>
          ) : (
            <form
              className="fin-inline-form"
              onSubmit={(e) => {
                e.preventDefault();
                const name = copyName.trim();
                if (!name) return;
                setCopyName(null);
                void write({
                  label: `Version ${name} made`,
                  call: () => api.newBudget({ entity: budget.entity, year: budget.year, name, copy_from: budget.id }),
                  onDone: (r) => {
                    void reloadMeta();
                    navigate(href(`/plan/${encodeURIComponent(r.budget.id)}`, { entity: global || undefined }));
                  },
                });
              }}
            >
              <input className="ui-input ui-input-small" aria-label="Name of the new version" value={copyName} autoFocus onChange={(e) => setCopyName(e.target.value)} onKeyDown={(e) => e.key === "Escape" && setCopyName(null)} />
              <button type="submit" className="ui-btn ui-btn-small ui-btn-primary">
                Copy
              </button>
            </form>
          ))}
        {canWrite && (
          <button type="button" className="ui-btn ui-btn-small" onClick={() => setImporting(true)}>
            <Icon name="arrow-up" size={14} /> Import CSV
          </button>
        )}
      </div>
      {showFact && !fact ? <Skeleton shape="row" count={4} /> : null}
      <BudgetGrid
        year={budget.year}
        months={months}
        nodes={nodes}
        categories={meta.categories}
        cells={cells}
        fact={showFact ? fact : null}
        readOnly={!canWrite}
        onChange={change}
        onBad={(bad) => toast({ text: `Not numbers, left as they were: ${bad.slice(0, 5).join("; ")}${bad.length > 5 ? ` and ${bad.length - 5} more` : ""}.`, tone: "error", ms: 8000 })}
      />
      <p className="ui-faint fin-pad">Amounts in {ent?.currency}. Typing into an expense row records money out; arrows move, Enter edits, a pasted block fills from the focused cell.</p>
      {importing && (
        <ImportCSV
          budget={budget}
          onClose={() => setImporting(false)}
          onDone={(b) => {
            setCells(cellsFromLines(b.lines, b.year));
            version.current = b.version ?? "";
          }}
          onUndone={reload}
        />
      )}
    </>
  );
}

function ImportCSV({ budget, onClose, onDone, onUndone }: { budget: Budget; onClose: () => void; onDone: (b: Budget) => void; onUndone: () => void }) {
  const write = useWrite();
  const [csv, setCsv] = useState("");
  const [unknown, setUnknown] = useState<string[] | null>(null);
  const run = () =>
    void write({
      label: "Plan imported",
      call: () => api.importBudget(budget.id, csv),
      onDone: (r) => {
        onDone(r.budget);
        if (r.unknown?.length) setUnknown(r.unknown);
        else onClose();
      },
      onUndone,
    });
  return (
    <Modal
      open
      onClose={onClose}
      title={`Import the ${budget.year} plan`}
      width={640}
      footer={
        <>
          <button type="button" className="ui-btn" onClick={onClose}>
            {unknown ? "Close" : "Cancel"}
          </button>
          {!unknown && (
            <button type="button" className="ui-btn ui-btn-primary" disabled={!csv.trim()} onClick={run}>
              Import
            </button>
          )}
        </>
      }
    >
      {unknown ? (
        <div role="status">
          <p>The plan is imported. {plural(unknown.length, "category was", "categories were")} not found and left out:</p>
          <ul className="fin-list">
            {unknown.map((u) => (
              <li key={u}>{u}</li>
            ))}
          </ul>
          <p>Add them in Setup › Categories or rename them in the file, then import again.</p>
        </div>
      ) : (
        <>
          <p>Paste the rows (a category, then twelve months) or rows of category, month and amount, or choose a file.</p>
          <textarea className="ui-input fin-mono" rows={10} aria-label="CSV" value={csv} onChange={(e) => setCsv(e.target.value)} placeholder={`category,${budget.year}-01,${budget.year}-02,…\nhosting,-1200,-1200,…`} />
          <input type="file" accept=".csv,text/csv,text/plain" aria-label="CSV file" onChange={async (e) => setCsv(await (e.target.files?.[0]?.text() ?? Promise.resolve("")))} />
        </>
      )}
    </Modal>
  );
}
