// Close: a strip of months for every entity, coloured by state (closed,
// ready, blocked), and the month view behind it: the checks (lines to
// confirm, statements, balances computed and stated, documents above the
// threshold), the balances an administrator types in for accounts without
// a statement, the Close button, Reopen with a reason, and the adjustments
// recorded after the close.

import { useMemo, useState } from "react";

import { Badge, EmptyState, Icon, Tooltip } from "@kit";

import { api, ApiError } from "../api";
import * as d from "../dec";
import { day, monthName, plural } from "../fmt";
import { Amount } from "../parts/Amount";
import { LoadView, PageHead, ReasonDialog, addMonth } from "../parts/ui";
import { href } from "../routes";
import { useFin, useLoad, useWrite } from "../store";
import type { Close, CloseProblem, CloseRow, CloseStatus } from "../types";
import { loadAllTxns } from "./Transactions";

export type MonthState = "closed" | "ready" | "blocked" | "future" | "before";

/** monthState: how a month of the strip is drawn. */
export function monthState(r: CloseRow | undefined, month: string, today: string): MonthState {
  if (r?.closed) return "closed";
  if (month >= today.slice(0, 7)) return "future";
  // The server lists the months from the entity's history start on; an
  // earlier month has nothing to close.
  if (!r) return "before";
  return r?.status.ready ? "ready" : "blocked";
}

const STATE_LABEL: Record<MonthState, string> = { closed: "Closed", ready: "Ready to close", blocked: "Not ready", future: "In progress", before: "Before the history starts" };

/** stripMonths: the twelve months up to the current one. */
export function stripMonths(today: string, n = 12): string[] {
  const m = today.slice(0, 7);
  return Array.from({ length: n }, (_, i) => addMonth(m, i - n + 1));
}

const PROBLEM_LABEL: Record<string, string> = {
  unconfirmed: "Lines to confirm",
  balance_mismatch: "Balance does not match the statement",
  no_statement: "No statement",
  previous_open: "The previous month is open",
  before_history: "Before the history starts",
  missing_document: "Document missing",
};

export function CloseScreen() {
  const { route, meta, entity } = useFin();
  const ent = route.id;
  const month = route.month;
  if (ent && month) return <MonthView entity={ent} month={month} />;
  const ents = meta.entities.filter((e) => !e.archived && (!entity || e.id === entity));
  return (
    <div className="fin-page fin-close">
      <PageHead title="Close" />
      {ents.length === 0 ? <EmptyState icon="lock" text="Add an entity first; months are closed per entity." /> : ents.map((e) => <Strip key={e.id} entity={e.id} />)}
    </div>
  );
}

function Strip({ entity }: { entity: string }) {
  const { tick, look, today, navigate } = useFin();
  const load = useLoad(() => api.closes(entity), [entity, tick]);
  const months = useMemo(() => stripMonths(today), [today]);
  return (
    <section className="fin-strip-block" aria-label={look.entityName(entity)}>
      <h2 className="ui-h3">{look.entityName(entity)}</h2>
      <LoadView load={load} shape="text">
        {(rows) => {
          const by = new Map(rows.map((r) => [r.month, r]));
          return (
            <ol className="fin-strip">
              {months.map((m) => {
                const r = by.get(m);
                const st = monthState(r, m, today);
                const note = r && !r.closed && r.status.unconfirmed ? `${plural(r.status.unconfirmed, "line")} to confirm` : STATE_LABEL[st];
                return (
                  <li key={m}>
                    <Tooltip label={`${monthName(m)}: ${note}`}>
                      <button type="button" className={`fin-month fin-month-${st}`} aria-label={`${monthName(m)}: ${note}`} disabled={st === "before"} onClick={() => navigate(`/close/${encodeURIComponent(entity)}/${m}`)}>
                        <span className="fin-month-name">{monthName(m, "short")}</span>
                        <span className="fin-month-mark" aria-hidden="true">
                          {st === "closed" ? (
                            <>
                              <Icon name="lock" size={12} /> Closed
                            </>
                          ) : st === "ready" ? (
                            <>
                              <Icon name="check" size={12} /> Ready
                            </>
                          ) : st === "blocked" ? (
                            r?.status.unconfirmed ? `${r.status.unconfirmed} to confirm` : "Not ready"
                          ) : st === "before" ? (
                            "No history"
                          ) : (
                            "In progress"
                          )}
                        </span>
                      </button>
                    </Tooltip>
                  </li>
                );
              })}
            </ol>
          );
        }}
      </LoadView>
    </section>
  );
}

function MonthView({ entity, month }: { entity: string; month: string }) {
  const { tick, look, navigate, meta } = useFin();
  const status = useLoad(() => api.closeStatus(entity, month), [entity, month, tick]);
  const close = meta.closes.find((c) => c.entity === entity && c.month === month && !c.open);
  return (
    <div className="fin-page fin-close">
      <PageHead title={`${look.entityName(entity)} · ${monthName(month)}`}>
        <span className="fin-inline-form">
          <button type="button" className="ui-btn ui-btn-small ui-btn-ghost" aria-label="Previous month" onClick={() => navigate(`/close/${encodeURIComponent(entity)}/${addMonth(month, -1)}`)}>
            <Icon name="chevron-left" size={14} />
          </button>
          <button type="button" className="ui-btn ui-btn-small ui-btn-ghost" aria-label="Next month" onClick={() => navigate(`/close/${encodeURIComponent(entity)}/${addMonth(month, 1)}`)}>
            <Icon name="chevron-right" size={14} />
          </button>
          <button type="button" className="ui-link-btn" onClick={() => navigate("/close")}>
            All months
          </button>
        </span>
      </PageHead>
      <LoadView load={status}>{(s) => <MonthBody status={s} close={close} reload={() => void status.reload()} />}</LoadView>
    </div>
  );
}

/** groupProblems: lines still to confirm become one check with their
 *  count (they are all handled in Review); other problems stay one by one. */
export function groupProblems(ps: readonly CloseProblem[]): CloseProblem[] {
  const open = ps.filter((p) => p.kind === "unconfirmed");
  const rest = ps.filter((p) => p.kind !== "unconfirmed");
  if (open.length <= 1) return [...ps];
  const accounts = new Set(open.map((p) => p.account).filter(Boolean));
  return [
    {
      kind: "unconfirmed",
      account: accounts.size === 1 ? open[0].account : undefined,
      detail: `${plural(open.length, "line")} of this month ${open.length === 1 ? "is" : "are"} not confirmed yet.`,
      blocking: open.some((p) => p.blocking),
    },
    ...rest,
  ];
}

function ProblemLine({ p, entity, month }: { p: CloseProblem; entity: string; month: string }) {
  const { look, navigate } = useFin();
  const go = () => {
    if (p.kind === "unconfirmed") navigate(href("/review", { entity, month }));
    else if (p.txn) navigate(`/txns/${encodeURIComponent(p.txn)}`);
    else if (p.kind === "no_statement") navigate(href("/setup/imports", { account: p.account }));
    else if (p.kind === "previous_open") navigate(`/close/${encodeURIComponent(entity)}/${addMonth(month, -1)}`);
  };
  const action = p.kind === "unconfirmed" ? "Review" : p.txn ? "Open the line" : p.kind === "no_statement" ? "Upload" : p.kind === "previous_open" ? "Open that month" : "";
  return (
    <li className={`fin-check${p.blocking ? " fin-check-block" : ""}`}>
      <Icon name={p.blocking ? "x" : "alert"} size={14} />
      <span>
        <strong>{PROBLEM_LABEL[p.kind] ?? p.kind}</strong>
        <span className="fin-check-detail">
          {p.account && p.kind !== "unconfirmed" && !p.detail.startsWith(look.accountName(p.account)) ? `${look.accountName(p.account)}: ` : ""}
          {p.detail}
        </span>
      </span>
      {action && (
        <button type="button" className="ui-btn ui-btn-small" onClick={go}>
          {action}
        </button>
      )}
    </li>
  );
}

function MonthBody({ status, close, reload }: { status: CloseStatus; close?: Close; reload: () => void }) {
  const { canAdmin, look, reloadMeta, meta } = useFin();
  const write = useWrite();
  const [typed, setTyped] = useState<Record<string, string>>({});
  const [reopen, setReopen] = useState(false);
  const [notReady, setNotReady] = useState<CloseStatus | null>(null);
  const shown = notReady ?? status;
  const closed = !!close;
  const ent = look.entity.get(status.entity);
  const noStatement = new Set(shown.problems.filter((p) => p.kind === "no_statement" && p.account).map((p) => p.account as string));
  const doClose = () => {
    const balances: Record<string, string> = {};
    for (const [k, v] of Object.entries(typed)) {
      const x = d.parseTyped(v);
      if (x !== null && v.trim()) balances[k] = x;
    }
    setNotReady(null);
    void write({
      label: `${monthName(status.month)} closed`,
      call: async () => {
        try {
          return await api.close(status.entity, status.month, Object.keys(balances).length ? balances : undefined);
        } catch (e) {
          if (e instanceof ApiError && e.body && typeof e.body === "object" && "status" in (e.body as object)) setNotReady((e.body as { status: CloseStatus }).status);
          throw e;
        }
      },
      onDone: () => {
        void reloadMeta();
        reload();
      },
      onUndone: () => {
        void reloadMeta();
        reload();
      },
    });
  };
  const blocking = shown.problems.filter((p) => p.blocking);
  const other = shown.problems.filter((p) => !p.blocking);
  const balances = closed ? close.balances : shown.balances;
  const accountsWithout = meta.accounts.filter((a) => a.entity === status.entity && noStatement.has(a.id));
  return (
    <>
      <div className="fin-close-head">
        {closed ? (
          <Badge tone="neutral">
            <Icon name="lock" size={12} /> Closed by {close.by} on {day(close.at.slice(0, 10))}
          </Badge>
        ) : shown.ready ? (
          <Badge tone="success">Ready to close</Badge>
        ) : (
          <Badge tone="warning">{plural(groupProblems(blocking).length, "problem")} before the close</Badge>
        )}
        <span className="ui-toolbar-gap" />
        {canAdmin && !closed && (
          <button type="button" className="ui-btn ui-btn-primary" disabled={blocking.some((p) => p.kind !== "no_statement") || accountsWithout.some((a) => !(typed[a.id] ?? "").trim())} onClick={doClose}>
            <Icon name="lock" size={14} /> Close {monthName(status.month)}
          </button>
        )}
        {canAdmin && closed && (
          <button type="button" className="ui-btn" onClick={() => setReopen(true)}>
            Reopen
          </button>
        )}
      </div>
      {!closed && (
        <section className="fin-psec">
          <h2 className="ui-h3">Checks</h2>
          {shown.problems.length === 0 ? (
            <p className="ui-faint">Every line is confirmed and every balance matches its statement.</p>
          ) : (
            <ul className="fin-checks">
              {groupProblems(blocking).map((p, i) => (
                <ProblemLine key={`b${i}`} p={p} entity={status.entity} month={status.month} />
              ))}
              {groupProblems(other).map((p, i) => (
                <ProblemLine key={`o${i}`} p={p} entity={status.entity} month={status.month} />
              ))}
            </ul>
          )}
        </section>
      )}
      {!closed && canAdmin && accountsWithout.length > 0 && (
        <section className="fin-psec">
          <h2 className="ui-h3">Balances without a statement</h2>
          <p className="ui-faint">For a wallet or a till, type the balance at the end of the month; the close records it as the statement.</p>
          <div className="fin-form-grid">
            {accountsWithout.map((a) => (
              <label key={a.id} className="fin-label">
                {a.name} ({a.currency})
                <input className="ui-input ui-tnum" inputMode="decimal" value={typed[a.id] ?? ""} onChange={(e) => setTyped({ ...typed, [a.id]: e.target.value })} />
              </label>
            ))}
          </div>
        </section>
      )}
      <section className="fin-psec">
        <h2 className="ui-h3">Balances at the end of {monthName(status.month)}</h2>
        {balances.length === 0 ? (
          <p className="ui-faint">No accounts.</p>
        ) : (
          <table className="fin-table fin-table-list">
            <thead>
              <tr>
                <th scope="col">Account</th>
                <th scope="col" className="fin-num">
                  Statement
                </th>
                <th scope="col" className="fin-num">
                  Computed
                </th>
                <th scope="col" className="fin-num">
                  Difference
                </th>
                <th scope="col" className="fin-num">
                  In {ent?.currency}
                </th>
                <th scope="col" className="fin-num">
                  USD
                </th>
              </tr>
            </thead>
            <tbody>
              {balances.map((b) => {
                const diff = b.statement ? d.sub(b.statement, b.computed) : "0";
                return (
                  <tr key={b.account}>
                    <th scope="row">{look.accountName(b.account)}</th>
                    <td className="fin-num">{b.statement ? <Amount value={b.statement} currency={b.currency} /> : <span className="ui-faint">—</span>}</td>
                    <td className="fin-num">
                      <Amount value={b.computed} currency={b.currency} />
                    </td>
                    <td className={`fin-num${d.isZero(diff) ? "" : " fin-neg"}`}>{d.isZero(diff) ? <span className="ui-faint">—</span> : <Amount value={diff} currency={b.currency} plus />}</td>
                    <td className="fin-num">
                      <Amount value={b.entity_amount} currency={ent?.currency ?? ""} />
                    </td>
                    <td className="fin-num">
                      <Amount value={b.usd} currency="USD" />
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        )}
      </section>
      {close?.reopened && close.reopened.length > 0 && (
        <section className="fin-psec">
          <h2 className="ui-h3">Reopened</h2>
          <ul className="fin-list">
            {close.reopened.map((r, i) => (
              <li key={i}>
                {day(r.at.slice(0, 10))} · {r.by}: {r.reason}
              </li>
            ))}
          </ul>
        </section>
      )}
      <Adjustments entity={status.entity} month={status.month} />
      <ReasonDialog
        open={reopen}
        title={`Reopen ${monthName(status.month)}`}
        label="Why it reopens"
        action="Reopen"
        onClose={() => setReopen(false)}
        onSubmit={(reason) => {
          setReopen(false);
          void write({
            label: `${monthName(status.month)} reopened`,
            call: () => api.reopen(status.entity, status.month, reason),
            onDone: () => {
              void reloadMeta();
              reload();
            },
            onUndone: () => {
              void reloadMeta();
              reload();
            },
          });
        }}
      >
        <p>Reopening lets the lines of this month change again. The reason stays in the history of the close.</p>
      </ReasonDialog>
    </>
  );
}

function Adjustments({ entity, month }: { entity: string; month: string }) {
  const { tick, navigate } = useFin();
  const load = useLoad(loadAllTxns, [tick]);
  return (
    <section className="fin-psec">
      <h2 className="ui-h3">Adjustments</h2>
      <LoadView load={load} shape="text">
        {(all) => {
          const adj = all.filter((t) => t.entity === entity && t.date.startsWith(month) && t.adjustment);
          return adj.length === 0 ? (
            <p className="ui-faint">No adjustments to this month.</p>
          ) : (
            <ul className="fin-list">
              {adj.map((t) => (
                <li key={t.id}>
                  <a
                    className="ui-link"
                    href={`/txns/${encodeURIComponent(t.id)}`}
                    onClick={(e) => {
                      e.preventDefault();
                      navigate(`/txns/${encodeURIComponent(t.id)}`);
                    }}
                  >
                    {day(t.date)} · {t.description}
                  </a>
                  <Amount value={t.amount} currency={t.currency} />
                  {(t.reason || t.note) && <span className="ui-faint">{t.reason || t.note}</span>}
                </li>
              ))}
            </ul>
          );
        }}
      </LoadView>
    </section>
  );
}
