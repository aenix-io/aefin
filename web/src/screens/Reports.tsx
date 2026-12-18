// Reports: one screen with a report picker, the period and the entity, the
// cash or accrual switch of the P&L, and the generic renderer. Every table
// exports to CSV for an editor (the accountant export also in the Czech
// form: semicolons and decimal commas), and the investor report drafts the
// monthly update as markdown to copy.

import { useState } from "react";

import { CopyButton, Modal, Segmented, Skeleton, Tabs } from "@kit";

import { api, errorText } from "../api";
import { monthName } from "../fmt";
import { ReportView } from "../parts/ReportView";
import { addMonth, LoadView, MonthInput, PageHead } from "../parts/ui";
import { href } from "../routes";
import { useFin, useLoad } from "../store";
import type { Table } from "../types";

export const REPORTS: { id: string; label: string }[] = [
  { id: "monthly", label: "Monthly pack" },
  { id: "planfact", label: "Plan and fact" },
  { id: "pnl", label: "P&L" },
  { id: "cashflow", label: "Cash flow" },
  { id: "forecast", label: "Forecast" },
  { id: "runway", label: "Runway" },
  { id: "people", label: "People" },
  { id: "customers", label: "Customers" },
  { id: "investor", label: "Investors" },
  { id: "intercompany", label: "Intercompany" },
  { id: "accountant", label: "Accountant export" },
];

type Preset = "month" | "last" | "quarter" | "ytd" | "12m";

/** presetRange: the months of a period preset around today. */
export function presetRange(p: Preset, today: string): { from: string; to: string } {
  const m = today.slice(0, 7);
  switch (p) {
    case "month":
      return { from: m, to: m };
    case "last": {
      const l = addMonth(m, -1);
      return { from: l, to: l };
    }
    case "quarter": {
      const mo = Number(m.slice(5));
      const start = `${m.slice(0, 4)}-${String(Math.floor((mo - 1) / 3) * 3 + 1).padStart(2, "0")}`;
      return { from: start, to: m };
    }
    case "ytd":
      return { from: `${m.slice(0, 4)}-01`, to: m };
    case "12m":
      return { from: addMonth(m, -11), to: m };
  }
}

const PRESETS: { id: Preset; label: string }[] = [
  { id: "month", label: "This month" },
  { id: "last", label: "Last month" },
  { id: "quarter", label: "This quarter" },
  { id: "ytd", label: "Year to date" },
  { id: "12m", label: "12 months" },
];

/** serverId: the report id the API knows (Forecast is two of them). */
export function serverId(id: string, horizon: string): string {
  return id === "forecast" ? (horizon === "13w" ? "forecast13w" : "forecast12m") : id;
}

export function Reports() {
  const { route, navigate, entity, today, look, canWrite, meta, tick } = useFin();
  const id = REPORTS.some((r) => r.id === route.id) ? (route.id as string) : "monthly";
  const q = route.query;
  const def = presetRange(id === "monthly" || id === "investor" || id === "accountant" ? "last" : "ytd", today);
  const from = q.from || def.from;
  const to = q.to || def.to;
  const basis = q.basis === "accrual" ? "accrual" : "cash";
  const horizon = q.horizon === "12m" ? "12m" : "13w";
  const version = q.version ?? "";
  const set = (patch: Record<string, string | undefined>) => navigate(href(`/reports/${id}`, { ...q, ...patch }), { replace: true });
  const needsEntity = id === "accountant";
  const sid = serverId(id, horizon);
  const load = useLoad(
    () =>
      needsEntity && !entity
        ? Promise.resolve(null)
        : api.report(sid, {
            entity: entity || undefined,
            from,
            to,
            basis: id === "pnl" ? basis : undefined,
            version: version || undefined,
          }),
    [sid, entity, from, to, basis, version, tick],
  );
  const [update, setUpdate] = useState(false);
  const params = (t: Table, extra: Record<string, string> = {}) => ({
    table: t.id,
    entity: entity || undefined,
    from,
    to,
    basis: id === "pnl" ? basis : undefined,
    version: version || undefined,
    ...extra,
  });
  const versions = meta.budgets ?? [];
  return (
    <div className="fin-page fin-reports">
      <PageHead title="Reports" />
      <Tabs
        label="Report"
        value={id}
        onChange={(v) =>
          navigate(
            href(`/reports/${v}`, {
              entity: entity || undefined,
              from: q.from,
              to: q.to,
            }),
          )
        }
        items={REPORTS.map((r) => ({ id: r.id, label: r.label }))}
      />
      <div className="fin-filters" role="group" aria-label="Period">
        {/* the forecast runs forward from today; months do not apply */}
        {id !== "forecast" && (
          <>
            <span className="fin-range">
              <MonthInput label="From month" value={from} onChange={(v) => set({ from: v || undefined })} />
              <span aria-hidden="true">–</span>
              <MonthInput label="To month" value={to} onChange={(v) => set({ to: v || undefined })} />
            </span>
            <span className="fin-presets">
              {PRESETS.map((p, i) => {
                const r = presetRange(p.id, today);
                // two presets can give the same months (year to date in December
                // is the last 12 months); the first one shows as chosen
                const first = PRESETS.findIndex((q) => {
                  const x = presetRange(q.id, today);
                  return x.from === from && x.to === to;
                });
                const on = first === i;
                return (
                  <button key={p.id} type="button" className={`ui-btn ui-btn-small${on ? " fin-on" : " ui-btn-ghost"}`} aria-pressed={on} onClick={() => set({ from: r.from, to: r.to })}>
                    {p.label}
                  </button>
                );
              })}
            </span>
          </>
        )}
        {id === "pnl" && (
          <Segmented<"cash" | "accrual">
            label="Basis"
            value={basis}
            onChange={(v) => set({ basis: v === "cash" ? undefined : v })}
            items={[
              { id: "cash", label: "Cash" },
              { id: "accrual", label: "Accrual" },
            ]}
          />
        )}
        {id === "forecast" && (
          <Segmented<"13w" | "12m">
            label="Horizon"
            value={horizon}
            onChange={(v) => set({ horizon: v === "13w" ? undefined : v })}
            items={[
              { id: "13w", label: "13 weeks" },
              { id: "12m", label: "12 months" },
            ]}
          />
        )}
        {(id === "planfact" || id === "runway" || id === "forecast") && versions.length > 0 && (
          <select className="ui-input ui-input-small" aria-label="Plan version" value={version} onChange={(e) => set({ version: e.target.value || undefined })}>
            <option value="">Active plan</option>
            {versions
              .filter((b) => !entity || b.entity === entity)
              .map((b) => (
                <option key={b.id} value={b.name}>
                  {look.entityName(b.entity)} {b.year}: {b.name}
                </option>
              ))}
          </select>
        )}
        <span className="ui-toolbar-gap" />
        {id === "investor" && (
          <button type="button" className="ui-btn ui-btn-small ui-btn-primary" onClick={() => setUpdate(true)}>
            Draft the investor update
          </button>
        )}
      </div>
      {needsEntity && !entity ? (
        <div className="fin-choose">
          <p>The accountant export is made for one entity. Choose it.</p>
          <div className="fin-presets">
            {meta.entities
              .filter((e) => !e.archived)
              .map((e) => (
                <button key={e.id} type="button" className="ui-btn" onClick={() => navigate(href(`/reports/${id}`, { ...q, entity: e.id }))}>
                  {e.name}
                </button>
              ))}
          </div>
        </div>
      ) : (
        <LoadView load={load} shape="card">
          {(r) =>
            r ? (
              <ReportView
                report={r}
                csv={canWrite ? (t) => api.reportCSV(sid, params(t)) : undefined}
                csvExtra={
                  canWrite && id === "accountant"
                    ? (t) => [
                        {
                          label: "CSV for Czech accounting software",
                          href: api.reportCSV(sid, params(t, { dialect: "cz" })),
                        },
                      ]
                    : undefined
                }
              />
            ) : null
          }
        </LoadView>
      )}
      {update && <InvestorUpdate month={to} onClose={() => setUpdate(false)} />}
    </div>
  );
}

function InvestorUpdate({ month, onClose }: { month: string; onClose: () => void }) {
  const load = useLoad(() => api.investorUpdate(month), [month]);
  return (
    <Modal open onClose={onClose} title={`Investor update for ${monthName(month)}`} width={720} footer={load.data ? <CopyButton text={load.data.markdown} label="Copy the markdown" small={false} /> : undefined}>
      {load.data ? <pre className="fin-markdown">{load.data.markdown}</pre> : load.error ? <p className="ui-danger-text">{errorText(load.error)}</p> : <Skeleton shape="text" count={10} />}
    </Modal>
  );
}
