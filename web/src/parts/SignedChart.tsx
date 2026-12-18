// SignedChart: grouped columns from a zero baseline that also go below it
// (net cash flow, profit and loss by month), and lines on the same scale.
// The kit's ColumnChart and LineChart start at zero; finance needs
// negatives. Same frame, colours, hover and table view as the kit's
// charts. Candidate for the kit.

import { useEffect, useState } from "react";

import { ChartFrame, type Slot } from "@kit-src/charts";

export interface SignedSeries {
  key: string;
  label: string;
  slot: Slot;
  kind: "bar" | "line";
  values: (number | null)[];
}

const PAD = { top: 12, right: 8, bottom: 22, left: 56 };

/** niceStep: 1, 2 or 5 times a power of ten, at least raw. */
export function niceStep(raw: number): number {
  if (!(raw > 0)) {
    return 1;
  }
  const p = 10 ** Math.floor(Math.log10(raw));
  for (const m of [1, 2, 5, 10]) {
    if (m * p >= raw) {
      return m * p;
    }
  }
  return 10 * p;
}

/** signedScale: the axis from the smallest to the largest value, zero
 *  included, in round steps. */
export function signedScale(values: readonly number[], steps = 4): { min: number; max: number; ticks: number[] } {
  const lo = Math.min(0, ...values);
  const hi = Math.max(0, ...values);
  if (lo === 0 && hi === 0) {
    return { min: 0, max: 1, ticks: [0, 1] };
  }
  const step = niceStep((hi - lo) / steps);
  const min = Math.floor(lo / step) * step;
  const max = Math.ceil(hi / step) * step;
  const out: number[] = [];
  for (let v = min; v <= max + step / 2; v += step) {
    out.push(Math.round(v / step) * step);
  }
  return { min, max, ticks: out };
}

/** useWidth: the plot's width, measured from the element once it is
 *  mounted (a callback ref, so a plot drawn after the first render, such as
 *  when the table view is switched back to the chart, is measured too). */
function useWidth(fallback: number): [(el: HTMLDivElement | null) => void, number] {
  const [el, setEl] = useState<HTMLDivElement | null>(null);
  const [w, setW] = useState(fallback);
  useEffect(() => {
    if (!el || typeof ResizeObserver === "undefined") {
      return;
    }
    const first = Math.floor(el.getBoundingClientRect().width);
    if (first > 0) setW(first);
    const ro = new ResizeObserver(([e]) => {
      const n = Math.floor(e.contentRect.width);
      if (n > 0) setW(n);
    });
    ro.observe(el);
    return () => ro.disconnect();
  }, [el]);
  return [setEl, w];
}

export function SignedChart({
  title,
  categories,
  series,
  format,
  exact,
  height = 200,
  onPick,
  empty,
}: {
  title: string;
  categories: readonly string[];
  series: readonly SignedSeries[];
  format: (v: number) => string;
  exact: (v: number) => string;
  height?: number;
  onPick?: (i: number) => void;
  empty?: string;
}) {
  const [ref, width] = useWidth(560);
  const [active, setActive] = useState<number | null>(null);
  const all = series.flatMap((s) => s.values.filter((v): v is number => v !== null));
  const sc = signedScale(all);
  const plotW = Math.max(40, width - PAD.left - PAD.right);
  const plotH = height - PAD.top - PAD.bottom;
  const y = (v: number) => PAD.top + ((sc.max - v) / (sc.max - sc.min)) * plotH;
  const band = categories.length ? plotW / categories.length : plotW;
  const bars = series.filter((s) => s.kind === "bar");
  const lines = series.filter((s) => s.kind === "line");
  const inner = Math.max(2, Math.min(28, (band * 0.7) / Math.max(1, bars.length)));
  const every = Math.max(1, Math.ceil(52 / Math.max(1, band)));
  const x0 = (i: number) => PAD.left + band * i + (band - inner * bars.length) / 2;
  const cx = (i: number) => PAD.left + band * (i + 0.5);
  const table = (
    <div className="sales-table-wrap">
      <table className="sales-table sales-table-compact">
        <thead>
          <tr>
            <th scope="col"> </th>
            {series.map((s) => (
              <th key={s.key} scope="col" className="sales-num">
                {s.label}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {categories.map((c, i) => (
            <tr key={c + i}>
              <th scope="row">{c}</th>
              {series.map((s) => (
                <td key={s.key} className="sales-num ui-tnum">
                  {s.values[i] === null || s.values[i] === undefined ? "—" : exact(s.values[i] as number)}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
  const legend =
    series.length > 1 ? (
      <ul className="sales-legend">
        {series.map((s) => (
          <li key={s.key}>
            <span className={`sales-swatch sales-fill-${s.slot}`} aria-hidden="true" />
            {s.label}
          </li>
        ))}
      </ul>
    ) : null;
  return (
    <ChartFrame title={title} table={table} legend={legend} empty={all.length === 0 ? (empty ?? "No data for this period.") : undefined}>
      <div ref={ref} className="sales-chart-plot fin-chart-plot">
        <svg width={width} height={height} role="group" aria-label={title}>
          {sc.ticks.map((t) => (
            <g key={t}>
              <line x1={PAD.left} x2={width - PAD.right} y1={y(t)} y2={y(t)} className={t === 0 ? "fin-axis-zero" : "sales-grid"} />
              <text x={PAD.left - 6} y={y(t) + 4} textAnchor="end" className="sales-axis">
                {format(t)}
              </text>
            </g>
          ))}
          {categories.map((c, i) =>
            i % every === 0 ? (
              <text key={c + i} x={cx(i)} y={height - 6} textAnchor="middle" className="sales-axis">
                {c}
              </text>
            ) : null,
          )}
          {bars.map((s, k) =>
            s.values.map((v, i) => {
              if (v === null || v === undefined) return null;
              const top = y(Math.max(0, v));
              const h = Math.max(1, Math.abs(y(v) - y(0)));
              return <rect key={`${s.key}${i}`} x={x0(i) + k * inner} y={top} width={Math.max(1, inner - 2)} height={h} rx={2} className={`sales-fill-${s.slot}${active !== null && active !== i ? " fin-dim" : ""}`} />;
            }),
          )}
          {lines.map((s) => {
            const pts = s.values.map((v, i) => (v === null ? null : `${cx(i)},${y(v)}`)).filter(Boolean);
            return <polyline key={s.key} points={pts.join(" ")} fill="none" className={`fin-line fin-stroke-${s.slot}`} />;
          })}
          {categories.map((c, i) => (
            <rect
              key={`hit${i}`}
              x={PAD.left + band * i}
              y={PAD.top}
              width={band}
              height={plotH}
              fill="transparent"
              tabIndex={0}
              role={onPick ? "button" : "img"}
              className={onPick ? "sales-hit sales-hit-pick" : "sales-hit"}
              aria-label={`${c}: ${series.map((s) => `${s.label} ${s.values[i] === null ? "none" : exact(s.values[i] as number)}`).join(", ")}`}
              onMouseEnter={() => setActive(i)}
              onMouseLeave={() => setActive(null)}
              onFocus={() => setActive(i)}
              onBlur={() => setActive(null)}
              onClick={onPick ? () => onPick(i) : undefined}
              onKeyDown={
                onPick
                  ? (e) => {
                      if (e.key === "Enter" || e.key === " ") {
                        e.preventDefault();
                        onPick(i);
                      }
                    }
                  : undefined
              }
            >
              <title>{`${c}: ${series.map((s) => `${s.label} ${s.values[i] === null ? "—" : exact(s.values[i] as number)}`).join(" · ")}`}</title>
            </rect>
          ))}
        </svg>
        {active !== null && (
          <div className="fin-chart-tip" role="status" style={{ left: Math.min(width - 180, Math.max(0, cx(active) - 90)) }}>
            <strong>{categories[active]}</strong>
            {series.map((s) => (
              <span key={s.key}>
                {s.label}: <span className="ui-tnum">{s.values[active] === null ? "—" : exact(s.values[active] as number)}</span>
              </span>
            ))}
          </div>
        )}
      </div>
    </ChartFrame>
  );
}
