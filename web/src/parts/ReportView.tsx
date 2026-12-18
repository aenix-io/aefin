// ReportView: the generic renderer of a Report: KPI tiles, charts from its
// series, and its tables with tree indentation, subtotal and total rows,
// sticky first column and header, and drill-down from any row that has
// one. Every table can be exported to CSV by an editor.

import type { KeyboardEvent } from "react";

import { ColumnChart, LineChart, type Slot } from "@kit-src/charts";
import { Icon } from "@kit";

import { toNumber } from "../dec";
import { money, moneyShort } from "../fmt";
import { drillHref } from "../routes";
import { useFin } from "../store";
import type { Report, Table } from "../types";
import { FinKpi } from "./Kpi";
import { cellText, chartGroups, rowCurrency, indent, negativeCell, numeric, rowClass, xLabel } from "./report";
import { SignedChart } from "./SignedChart";

export interface ReportViewProps {
  report: Report;
  /** csv: the download link of a table, when the visitor may export. */
  csv?: (table: Table) => string | null;
  /** csvExtra: more export links per table (the Czech dialect). */
  csvExtra?: (table: Table) => { label: string; href: string }[];
  /** only: render these parts (the Home screen picks its own layout). */
  only?: ("kpis" | "charts" | "tables" | "notes")[];
  tables?: string[];
}

export function ReportView({ report, csv, csvExtra, only, tables }: ReportViewProps) {
  const { navigate } = useFin();
  const show = (p: "kpis" | "charts" | "tables" | "notes") => !only || only.includes(p);
  const shown = (report.tables ?? []).filter((t) => !tables || tables.includes(t.id));
  return (
    <div className="fin-report">
      {show("kpis") && report.kpis?.length > 0 && <KpiRow report={report} />}
      {show("charts") && <ReportCharts report={report} />}
      {show("tables") &&
        shown.map((t) => (
          <ReportTable key={t.id} table={t} currency={report.currency} onDrill={(d) => navigate(drillHref(d))} csv={csv?.(t) ?? null} extra={csvExtra?.(t) ?? []} />
        ))}
      {show("notes") && report.notes?.length > 0 && (
        <div className="fin-notes">
          {report.notes.map((n, i) => (
            <p key={i} className="ui-faint">
              {n}
            </p>
          ))}
        </div>
      )}
    </div>
  );
}

export function KpiRow({ report, ids }: { report: Report; ids?: string[] }) {
  const { navigate } = useFin();
  const kpis = ids ? report.kpis.filter((k) => ids.includes(k.id)) : report.kpis;
  return (
    <div className="fin-kpis">
      {kpis.map((k) => (
        <FinKpi key={k.id} kpi={k} currency={report.currency} onOpen={k.drill ? () => navigate(drillHref(k.drill as string)) : undefined} />
      ))}
    </div>
  );
}

export function ReportCharts({ report, height = 200 }: { report: Report; height?: number }) {
  // a chart of zeros says nothing; the tables say it better
  const groups = chartGroups(report).filter((g) => g.series.some((s) => s.points.some((p) => toNumber(p.y) !== 0)));
  const cur = report.currency || "USD";
  const fmt = (v: number) => moneyShort(v, cur);
  const exact = (v: number) => money(String(v), cur);
  if (!groups.length) {
    return null;
  }
  return (
    <div className={`fin-charts${groups.length > 1 ? " fin-charts-two" : ""}`}>
      {groups.map((g) => {
        const cats = g.categories.map((x) => xLabel(x, g.categories));
        const title = g.series.map((s) => s.label).join(", ");
        if (g.signed || g.kind === "mixed") {
          return (
            <SignedChart
              key={g.key}
              title={title}
              categories={cats}
              height={height}
              format={fmt}
              exact={exact}
              series={g.series.map((s, i) => ({ key: s.id, label: s.label, slot: (i + 1) as Slot, kind: s.kind === "line" || s.kind === "area" ? "line" : "bar", values: s.points.map((p) => toNumber(p.y)) }))}
            />
          );
        }
        if (g.kind === "line") {
          return <LineChart key={g.key} title={title} categories={cats} height={height} format={fmt} series={g.series.map((s, i) => ({ key: s.id, label: s.label, slot: (i + 1) as Slot, values: s.points.map((p) => toNumber(p.y)) }))} />;
        }
        return <ColumnChart key={g.key} title={title} categories={cats} height={height} format={fmt} exact={exact} series={g.series.map((s, i) => ({ key: s.id, label: s.label, slot: (i + 1) as Slot, values: s.points.map((p) => toNumber(p.y)) }))} />;
      })}
    </div>
  );
}

export function ReportTable({ table, currency, onDrill, csv, extra = [] }: { table: Table; currency: string; onDrill: (drill: string) => void; csv?: string | null; extra?: { label: string; href: string }[] }) {
  const cols = table.columns ?? [];
  const onKey = (drill: string | undefined) => (e: KeyboardEvent) => {
    if (drill && (e.key === "Enter" || e.key === " ")) {
      e.preventDefault();
      onDrill(drill);
    }
  };
  return (
    <section className="fin-rtable" aria-label={table.title}>
      <div className="fin-rtable-head">
        <h2 className="ui-h3">{table.title}</h2>
        <span className="ui-toolbar-gap" />
        {csv && (
          <a className="ui-btn ui-btn-small ui-btn-ghost" href={csv} download>
            <Icon name="arrow-down" size={14} /> CSV
          </a>
        )}
        {extra.map((x) => (
          <a key={x.href} className="ui-btn ui-btn-small ui-btn-ghost" href={x.href} download>
            <Icon name="arrow-down" size={14} /> {x.label}
          </a>
        ))}
      </div>
      {table.rows.length === 0 ? (
        <p className="ui-faint fin-pad">No rows for this period.</p>
      ) : (
        <div className="fin-rtable-scroll" tabIndex={0} aria-label={`${table.title}, scrollable`}>
          <table className="fin-table">
            <thead>
              <tr>
                {cols.map((c, i) => (
                  <th key={c.key} scope="col" className={`${numeric(c) ? "fin-num" : ""}${i === 0 ? " fin-sticky" : ""}`}>
                    {c.label}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {table.rows.map((r) => (
                <tr key={r.key} className={rowClass(r)} tabIndex={r.drill ? 0 : undefined} onClick={r.drill ? () => onDrill(r.drill as string) : undefined} onKeyDown={onKey(r.drill)} title={r.drill ? "Show the transactions" : undefined}>
                  {cols.map((c, i) => {
                    const cell = r.cells[c.key];
                    const text = cellText(cell, c, rowCurrency(r, c, currency));
                    if (i === 0) {
                      return (
                        <th key={c.key} scope="row" className="fin-sticky" style={{ paddingLeft: indent(r) }}>
                          {text}
                        </th>
                      );
                    }
                    return (
                      <td key={c.key} className={`${numeric(c) ? "fin-num ui-tnum" : ""}${negativeCell(cell, c) ? " fin-neg" : ""}`}>
                        {text}
                      </td>
                    );
                  })}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}
