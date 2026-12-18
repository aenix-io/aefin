// Home: where the money stands. Cash by entity and in total, burn, runway,
// plan and fact with the largest deviations, overdue receivables (the home
// report's tiles, chart and tables, each number opening what is behind it),
// then what needs doing: the review queue per entity, the next close of
// each entity with its readiness, and the accounts still missing last
// month's statement.

import { Badge, EmptyState, Icon, Skeleton } from "@kit";

import { api } from "../api";
import { monthName, plural } from "../fmt";
import { KpiRow, ReportCharts, ReportView } from "../parts/ReportView";
import { addMonth, LoadView, PageHead } from "../parts/ui";
import { href } from "../routes";
import { useFin, useLoad } from "../store";
import type { Account, CloseRow, Import } from "../types";

export function Home() {
  const { entity, tick, look, canWrite, meta } = useFin();
  if (meta.accounts.length === 0) {
    return (
      <div className="fin-page fin-home">
        <PageHead title="aefin" />
        <HomeEmpty />
      </div>
    );
  }
  return <HomeBody entity={entity} tick={tick} title={entity ? look.entityName(entity) : "All entities"} canWrite={canWrite} />;
}

function HomeBody({ entity, tick, title, canWrite }: { entity: string; tick: number; title: string; canWrite: boolean }) {
  const report = useLoad(() => api.report("home", { entity: entity || undefined }), [entity, tick]);
  return (
    <div className="fin-page fin-home">
      <PageHead title={title} sub={report.data?.params?.as_of ? `As of ${report.data.params.as_of}` : undefined} />
      <LoadView load={report} shape="card">
        {(r) => (
          <>
            <KpiRow report={r} />
            <ReportCharts report={r} height={220} />
          </>
        )}
      </LoadView>
      <div className="fin-blocks">
        <ReviewBlock />
        <ClosesBlock />
        {canWrite && <StatementsBlock />}
      </div>
      {report.data && report.data.tables.length > 0 && <ReportView report={report.data} only={["tables", "notes"]} />}
    </div>
  );
}

function ReviewBlock() {
  const { entity, tick, navigate, meta } = useFin();
  const load = useLoad(() => api.review(entity || undefined), [entity, tick]);
  const per = new Map<string, number>();
  for (const c of load.data?.counts ?? []) per.set(c.entity, (per.get(c.entity) ?? 0) + c.count);
  const ents = meta.entities.filter((e) => !e.archived && (!entity || e.id === entity));
  const total = [...per.values()].reduce((a, b) => a + b, 0);
  return (
    <section className="fin-block" aria-labelledby="home-review">
      <h2 id="home-review" className="ui-h3">
        To review
      </h2>
      {!load.data ? (
        <Skeleton shape="text" count={3} />
      ) : total === 0 ? (
        <p className="ui-faint">Every line is confirmed.</p>
      ) : (
        <ul className="fin-block-list">
          {ents.map((e) => (
            <li key={e.id}>
              <span>{e.name}</span>
              <span className="ui-tnum">{per.get(e.id) ? plural(per.get(e.id) as number, "line") : <span className="ui-faint">none</span>}</span>
              {!!per.get(e.id) && (
                <button type="button" className="ui-btn ui-btn-small" onClick={() => navigate(href("/review", { entity: e.id }))}>
                  Review
                </button>
              )}
            </li>
          ))}
        </ul>
      )}
      {total > 0 && (
        <button type="button" className="ui-btn ui-btn-primary ui-btn-small" onClick={() => navigate(href("/review", { entity: entity || undefined }))}>
          Review {plural(total, "line")}
        </button>
      )}
    </section>
  );
}

/** nextClose: the first month after the last closed one (or the history
 *  start) and its status. */
export function nextClose(rows: readonly CloseRow[]): CloseRow | null {
  const sorted = [...rows].sort((a, b) => a.month.localeCompare(b.month));
  return sorted.find((r) => !r.closed) ?? null;
}

function closeWords(r: CloseRow): { text: string; tone: "success" | "warning" | "danger" | "neutral" } {
  if (r.status.ready) return { text: "Ready to close", tone: "success" };
  if (r.status.unconfirmed) return { text: `${plural(r.status.unconfirmed, "line")} to confirm`, tone: "warning" };
  const blocking = r.status.problems.filter((p) => p.blocking);
  if (blocking.some((p) => p.kind === "balance_mismatch")) return { text: "Balance does not match", tone: "danger" };
  if (blocking.some((p) => p.kind === "no_statement")) return { text: "Statement missing", tone: "warning" };
  return { text: blocking[0]?.detail ?? "Not ready", tone: "neutral" };
}

function ClosesBlock() {
  const { entity, tick, meta, navigate } = useFin();
  const ents = meta.entities.filter((e) => !e.archived && (!entity || e.id === entity));
  const load = useLoad(() => Promise.all(ents.map((e) => api.closes(e.id).then((rows) => ({ e, next: nextClose(rows) })))), [entity, tick, ents.length]);
  return (
    <section className="fin-block" aria-labelledby="home-closes">
      <h2 id="home-closes" className="ui-h3">
        Next closes
      </h2>
      {!load.data ? (
        <Skeleton shape="text" count={3} />
      ) : (
        <ul className="fin-block-list">
          {load.data.map(({ e, next }) => {
            const w = next ? closeWords(next) : null;
            return (
              <li key={e.id}>
                <span>{e.name}</span>
                {next && w ? (
                  <>
                    <span>{monthName(next.month)}</span>
                    <Badge tone={w.tone}>{w.text}</Badge>
                    <button type="button" className="ui-btn ui-btn-small" onClick={() => navigate(`/close/${encodeURIComponent(e.id)}/${next.month}`)}>
                      Open
                    </button>
                  </>
                ) : (
                  <span className="ui-faint">Every month is closed.</span>
                )}
              </li>
            );
          })}
        </ul>
      )}
    </section>
  );
}

/** missingStatements: money accounts with no accepted import covering the
 *  month (wallets and tills are checked at the close instead). */
export function missingStatements(accounts: readonly Account[], imports: readonly Import[], month: string, entity: string): Account[] {
  const first = `${month}-01`;
  const last = `${month}-31`;
  return accounts.filter(
    (a) =>
      !a.archived &&
      (a.kind === "bank" || a.kind === "card" || a.kind === "processor") &&
      (!entity || a.entity === entity) &&
      (!a.opening_date || a.opening_date <= last) &&
      !imports.some((i) => i.account === a.id && i.status === "accepted" && i.from <= last && i.to >= first),
  );
}

function StatementsBlock() {
  const { entity, tick, meta, navigate, today, look } = useFin();
  const month = addMonth(today.slice(0, 7), -1);
  const load = useLoad(() => api.imports(undefined, month), [tick, month]);
  return (
    <section className="fin-block" aria-labelledby="home-stm">
      <h2 id="home-stm" className="ui-h3">
        Statements for {monthName(month)}
      </h2>
      <LoadView load={load} shape="text">
        {(imports) => {
          const missing = missingStatements(meta.accounts, imports, month, entity);
          return missing.length === 0 ? (
            <p className="ui-faint">Every account has its statement.</p>
          ) : (
            <ul className="fin-block-list">
              {missing.map((a) => (
                <li key={a.id}>
                  <span>{a.name}</span>
                  <span className="ui-faint">{look.entityName(a.entity)}</span>
                  <button type="button" className="ui-btn ui-btn-small" onClick={() => navigate(href("/setup/imports", { account: a.id }))}>
                    <Icon name="attach" size={14} /> Upload
                  </button>
                </li>
              ))}
            </ul>
          );
        }}
      </LoadView>
    </section>
  );
}

export function HomeEmpty() {
  const { navigate, canAdmin } = useFin();
  return canAdmin ? (
    <EmptyState icon="money" text="There are no accounts yet. Add the entities and their accounts, then upload the first statement." primary={{ label: "Add an account", run: () => navigate("/setup/accounts") }} />
  ) : (
    <EmptyState icon="money" text="There are no accounts yet. An administrator adds them in Setup." />
  );
}
