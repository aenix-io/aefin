// FinKpi: a headline number of a report. It uses the kit's tile styles
// (charts.tsx KpiTile) but says what a click opens ("Show the
// transactions") and carries the KPI's own unit, tone and missing reason.
// Candidate for the kit: KpiTile with an openLabel.

import { Sparkline } from "@kit-src/charts";

import { byUnit } from "../fmt";
import type { KPI } from "../types";

export function FinKpi({ kpi, currency: reportCurrency, onOpen, spark, openLabel = "Show the transactions" }: { kpi: KPI; currency: string; onOpen?: () => void; spark?: readonly number[]; openLabel?: string }) {
  const currency = kpi.currency || reportCurrency;
  const value = kpi.missing ? "—" : byUnit(kpi.value, kpi.unit, currency, { short: kpi.unit === "money" && Math.abs(Number(kpi.value)) >= 100000 });
  const tone = kpi.tone === "good" ? "good" : kpi.tone === "bad" ? "bad" : kpi.tone === "warn" ? "flat" : "flat";
  const body = (
    <>
      <span className="sales-kpi-label">{kpi.label}</span>
      <span className={`sales-kpi-value ui-tnum${kpi.tone === "bad" ? " fin-neg" : kpi.tone === "warn" ? " ui-warning-text" : ""}`}>{value}</span>
      {kpi.missing ? <span className="sales-kpi-sub">{kpi.missing}</span> : kpi.hint ? <span className="sales-kpi-sub">{kpi.hint}</span> : null}
      <span className="sales-kpi-foot">
        {kpi.delta !== undefined && kpi.delta !== null && !kpi.missing ? (
          <span className={`sales-kpi-delta sales-kpi-${tone}`}>
            {byUnit(kpi.delta, kpi.unit, currency, { plus: true, short: kpi.unit === "money" })}
            <span className="sales-kpi-cmp"> on the previous period</span>
          </span>
        ) : (
          <span className="sales-kpi-cmp"> </span>
        )}
        {spark && spark.length > 1 && <Sparkline values={spark} />}
      </span>
    </>
  );
  return onOpen ? (
    <button type="button" className="sales-kpi sales-kpi-open fin-kpi" onClick={onOpen}>
      {body}
      <span className="ui-visually-hidden"> {openLabel}</span>
    </button>
  ) : (
    <div className="sales-kpi fin-kpi">{body}</div>
  );
}
