// Transfers and intercompany: the paired legs of money moving inside the
// group, the proposed pairs (Enter or A accepts the focused one, J/K move),
// the intercompany lines still without a pair, and the intercompany report
// beside them.

import { useMemo, useState } from "react";

import { Badge, EmptyState, Icon, Kbd, useShortcut } from "@kit";

import { api } from "../api";
import { day, pct, plural } from "../fmt";
import { Amount } from "../parts/Amount";
import { ReportView } from "../parts/ReportView";
import { LoadView } from "../parts/ui";
import { href } from "../routes";
import { useFin, useLoad, useWrite } from "../store";
import type { PairProposal, PairsView, Txn } from "../types";
import { loadAllTxns } from "./Transactions";
import { MEANING_LABEL, PAIR_LABEL } from "./TxnPanel";

export function Transfers() {
  const { entity, route, tick } = useFin();
  const month = route.query.month ?? "";
  const pairs = useLoad(() => api.pairs(entity || undefined, month || undefined), [entity, month, tick]);
  const txns = useLoad(loadAllTxns, [tick]);
  const report = useLoad(() => api.report("intercompany", { entity: entity || undefined, from: month || undefined, to: month || undefined }), [entity, month, tick]);
  const byId = useMemo(() => new Map((txns.data ?? []).map((t) => [t.id, t])), [txns.data]);
  return (
    <div className="fin-split-view">
      <div className="fin-split-main">
        <LoadView load={pairs}>{(p) => <PairsBody view={p} byId={byId} reload={() => void pairs.reload()} />}</LoadView>
      </div>
      <aside className="fin-split-side" aria-label="Intercompany report">
        <LoadView load={report} shape="card">
          {(r) => <ReportView report={r} />}
        </LoadView>
      </aside>
    </div>
  );
}

function Leg({ t, id }: { t?: Txn; id: string }) {
  const { look, navigate, entity } = useFin();
  if (!t) return <span className="ui-faint">{id}</span>;
  const to = href(`/txns/${encodeURIComponent(t.id)}`, { entity: entity || undefined });
  return (
    <a
      className="fin-leg"
      href={to}
      onClick={(e) => {
        e.preventDefault();
        navigate(to);
      }}
    >
      <Amount value={t.amount} currency={t.currency} />
      <span className="ui-faint">
        {look.accountName(t.account)} · {look.entityName(t.entity)} · {day(t.date)}
      </span>
    </a>
  );
}

function PairsBody({ view, byId, reload }: { view: PairsView; byId: Map<string, Txn>; reload: () => void }) {
  const { canWrite } = useFin();
  const write = useWrite();
  const [focus, setFocus] = useState(0);
  const [accepted, setAccepted] = useState<string[]>([]);
  const proposals = view.proposals.filter((p) => !accepted.includes(`${p.out}|${p.in}`));
  const accept = (p: PairProposal) => {
    const key = `${p.out}|${p.in}`;
    void write({
      label: `${PAIR_LABEL[p.kind] ?? "Pair"} paired`,
      apply: () => setAccepted((a) => [...a, key]),
      rollback: () => setAccepted((a) => a.filter((x) => x !== key)),
      call: () => api.pair({ out: p.out, in: p.in, kind: p.kind, meaning: p.meaning }),
      onDone: reload,
      onUndone: () => {
        setAccepted((a) => a.filter((x) => x !== key));
        reload();
      },
    });
  };
  const on = canWrite && proposals.length > 0;
  useShortcut("j", () => setFocus((f) => Math.min(proposals.length - 1, f + 1)), { label: "Next proposed pair", group: "Transfers", enabled: on });
  useShortcut("k", () => setFocus((f) => Math.max(0, f - 1)), { label: "Previous proposed pair", group: "Transfers", enabled: on });
  useShortcut("enter", () => proposals[focus] && accept(proposals[focus]), { label: "Accept the proposed pair", group: "Transfers", enabled: on });
  useShortcut("a", () => proposals[focus] && accept(proposals[focus]), { label: "Accept the proposed pair", group: "Transfers", enabled: on, id: "tr-a" });

  return (
    <>
      <section className="fin-psec">
        <h2 className="ui-h3">
          Proposed pairs {proposals.length > 0 && <span className="ui-faint ui-tnum">{proposals.length}</span>}
          {on && (
            <span className="fin-keys-hint">
              <Kbd keys="enter" /> accept · <Kbd keys="j" /> <Kbd keys="k" /> move
            </span>
          )}
        </h2>
        {proposals.length === 0 ? (
          <p className="ui-faint">No pairs to accept.</p>
        ) : (
          <ul className="fin-pairs" role="listbox" aria-label="Proposed pairs">
            {proposals.map((p, i) => (
              <li key={`${p.out}|${p.in}`} role="option" aria-selected={i === focus} className={`fin-pair${i === focus ? " fin-qrow-focus" : ""}`} onClick={() => setFocus(i)}>
                <div className="fin-pair-legs">
                  <Leg t={byId.get(p.out)} id={p.out} />
                  <Icon name="arrow-right" size={14} />
                  <Leg t={byId.get(p.in)} id={p.in} />
                </div>
                <div className="fin-pair-meta">
                  <span>{PAIR_LABEL[p.kind] ?? p.kind}</span>
                  {p.meaning && <span className="ui-faint">{MEANING_LABEL[p.meaning] ?? p.meaning}</span>}
                  <span className="ui-faint">{p.reason}</span>
                  <Badge tone={p.score >= 0.9 ? "success" : "warning"}>{pct(p.score)}</Badge>
                  {canWrite && (
                    <button type="button" className="ui-btn ui-btn-small" onClick={() => accept(p)}>
                      Pair them
                    </button>
                  )}
                </div>
              </li>
            ))}
          </ul>
        )}
      </section>
      <section className="fin-psec">
        <h2 className="ui-h3">Intercompany lines without a pair</h2>
        {view.unpaired_intercompany.length === 0 ? (
          <p className="ui-faint">Every intercompany line has its other side.</p>
        ) : (
          <ul className="fin-list">
            {view.unpaired_intercompany.map((t) => (
              <li key={t.id}>
                <Leg t={t} id={t.id} />
                <span className="ui-ellipsis">{t.counterparty || t.description}</span>
              </li>
            ))}
          </ul>
        )}
      </section>
      <section className="fin-psec">
        <h2 className="ui-h3">Paired</h2>
        {view.pairs.length === 0 ? (
          <EmptyState icon="split" text="No transfers are paired yet." />
        ) : (
          <table className="fin-table fin-table-list">
            <thead>
              <tr>
                <th scope="col">Kind</th>
                <th scope="col">Left</th>
                <th scope="col">Arrived</th>
                <th scope="col" className="fin-num">
                  Fee, USD
                </th>
                <th scope="col" className="fin-num">
                  FX difference, USD
                </th>
              </tr>
            </thead>
            <tbody>
              {view.pairs.map((p) => (
                <tr key={p.id}>
                  <th scope="row">
                    {PAIR_LABEL[p.kind] ?? p.kind}
                    {p.meaning && <div className="ui-faint">{MEANING_LABEL[p.meaning] ?? p.meaning}</div>}
                  </th>
                  <td>
                    <Leg t={byId.get(p.out)} id={p.out} />
                  </td>
                  <td>
                    <Leg t={byId.get(p.in)} id={p.in} />
                  </td>
                  <td className="fin-num">{p.fee ? <Amount value={p.fee} currency="USD" /> : "—"}</td>
                  <td className="fin-num">{p.fx_diff ? <Amount value={p.fx_diff} currency="USD" /> : "—"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
        <p className="ui-faint">{plural(view.pairs.length, "pair")}</p>
      </section>
    </>
  );
}
