// Statement imports: drop a file, aefin names its format and guesses the
// account; a CSV shows its columns to map with a preview of the rows they
// produce. After the import, the lines added, the duplicates skipped and,
// when the statement's balances do not add up, the numbers that differ.
// Below, the imports of the account, each removable with undo.

import { useMemo, useState } from "react";

import { Badge, EmptyState, Icon } from "@kit";

import { api, errorText } from "../../api";
import * as d from "../../dec";
import { day, money, plural } from "../../fmt";
import { Amount } from "../../parts/Amount";
import { DropZone, LoadView } from "../../parts/ui";
import { useFin, useLoad, useWrite } from "../../store";
import type { CsvMapping, Import, ImportResult, Sniff } from "../../types";
import { SectionHead } from "./common";
import { balanceGap, DATE_FORMATS, preview } from "./csvpreview";

export const FORMAT_LABEL: Record<string, string> = {
  camt053: "camt.053",
  fio: "Fio JSON",
  wise: "Wise CSV",
  abo: "ABO/GPC",
  gpc: "ABO/GPC",
  mt940: "MT940",
  ofx: "OFX",
  csv: "CSV",
  pdf: "PDF",
  isdoc: "ISDOC invoice",
  rows: "Rows from Claude",
};

const MAP_FIELDS: { key: keyof CsvMapping; label: string }[] = [
  { key: "date", label: "Date" },
  { key: "amount", label: "Amount" },
  { key: "credit", label: "Money in" },
  { key: "debit", label: "Money out" },
  { key: "currency", label: "Currency" },
  { key: "counterparty", label: "Counterparty" },
  { key: "counterparty_account", label: "Counterparty account" },
  { key: "description", label: "Description" },
  { key: "reference", label: "Reference" },
  { key: "vs", label: "Variable symbol" },
  { key: "bank_id", label: "Bank's line id" },
  { key: "value_date", label: "Value date" },
  { key: "balance", label: "Balance after" },
];

interface Pending {
  file: File;
  sniff: Sniff;
  account: string;
  mapping?: CsvMapping;
}

export function Imports() {
  const { meta, route, navigate, canWrite, look, entity } = useFin();
  const write = useWrite();
  const accounts = meta.accounts.filter((a) => !a.archived && (!entity || a.entity === entity));
  const account = route.query.account ?? "";
  const [pending, setPending] = useState<Pending | null>(null);
  const [sniffing, setSniffing] = useState(false);
  const [error, setError] = useState("");
  const [result, setResult] = useState<ImportResult | null>(null);
  const list = useLoad(() => api.imports(account || undefined), [account, result]);
  const setAccount = (a: string) => navigate(`/setup/imports${a ? `?account=${encodeURIComponent(a)}` : ""}`, { replace: true });

  const onFiles = async (files: File[]) => {
    const file = files[0];
    setError("");
    setResult(null);
    setPending(null);
    setSniffing(true);
    try {
      const s = await api.sniff(file);
      setPending({ file, sniff: s, account: s.account_guess || account || s.accounts[0] || "", mapping: s.mapping });
    } catch (e) {
      setError(errorText(e));
    } finally {
      setSniffing(false);
    }
  };
  const run = () => {
    if (!pending) return;
    const p = pending;
    void write({
      label: `${p.file.name} imported`,
      call: () => api.importFile(p.file, p.account, p.sniff.format, p.sniff.format === "csv" ? p.mapping : undefined),
      onDone: (r) => {
        setResult(r);
        setPending(null);
        if (p.account !== account) setAccount(p.account);
      },
      onUndone: () => {
        setResult(null);
        void list.reload();
      },
    });
  };

  return (
    <>
      <SectionHead title="Imports">
        <select className="ui-input ui-input-small" aria-label="Account" value={account} onChange={(e) => setAccount(e.target.value)}>
          <option value="">All accounts</option>
          {accounts.map((a) => (
            <option key={a.id} value={a.id}>
              {a.name} · {look.entityName(a.entity)}
            </option>
          ))}
        </select>
      </SectionHead>
      {canWrite &&
        (accounts.length === 0 ? (
          <EmptyState icon="money" text="Add an account first; every statement belongs to one." primary={{ label: "Add an account", run: () => navigate("/setup/accounts") }} />
        ) : (
          <DropZone label="Drop a statement: camt.053, Fio JSON, Wise CSV, ABO/GPC, MT940, OFX or CSV" accept=".xml,.json,.csv,.txt,.gpc,.abo,.sta,.mt940,.ofx,.pdf" onFiles={(f) => void onFiles(f)} disabled={sniffing}>
            {sniffing && <p role="status">Reading the file…</p>}
            {error && (
              <p className="ui-danger-text" role="alert">
                {error}
              </p>
            )}
          </DropZone>
        ))}
      {pending && <PendingView p={pending} set={setPending} run={run} cancel={() => setPending(null)} />}
      {result && <ResultView r={result} />}
      <LoadView load={list}>
        {(imports) => (
          <ImportList
            imports={imports}
            onRemove={(i) =>
              void write({
                label: `${i.file_name} removed, ${plural(i.added, "line")} with it`,
                call: () => api.deleteImport(i.id),
                onDone: () => void list.reload(),
                onUndone: () => void list.reload(),
              })
            }
          />
        )}
      </LoadView>
    </>
  );
}

function PendingView({ p, set, run, cancel }: { p: Pending; set: (p: Pending) => void; run: () => void; cancel: () => void }) {
  const { meta, look } = useFin();
  const s = p.sniff;
  const acc = meta.accounts.find((a) => a.id === p.account);
  const csv = s.format === "csv" && s.headers && s.rows;
  const pv = useMemo(() => (csv && p.mapping ? preview(s.headers ?? [], s.rows ?? [], p.mapping, acc?.currency ?? s.currency ?? "") : null), [csv, p.mapping, s, acc]);
  const blocked = !!s.problem;
  const accounts = (s.accounts.length ? meta.accounts.filter((a) => s.accounts.includes(a.id)) : meta.accounts).filter((a) => !a.archived);
  const setMap = (k: keyof CsvMapping, v: string) => set({ ...p, mapping: { ...(p.mapping ?? {}), [k]: v } });
  return (
    <section className="fin-psec fin-pending" aria-label={`Import of ${p.file.name}`}>
      <h3 className="ui-h3">
        {p.file.name} <Badge tone="neutral">{FORMAT_LABEL[s.format] ?? s.format}</Badge>
      </h3>
      {blocked ? (
        <p role="status">{s.problem}</p>
      ) : (
        <>
          <p>
            {s.from && s.to ? `${day(s.from)} – ${day(s.to)}` : ""}
            {s.count ? ` · ${plural(s.count, "line")}` : ""}
            {s.currency ? ` · ${s.currency}` : ""}
          </p>
          <label className="fin-label">
            Into the account
            <select className="ui-input" value={p.account} onChange={(e) => set({ ...p, account: e.target.value })}>
              <option value="">Choose the account</option>
              {accounts.map((a) => (
                <option key={a.id} value={a.id}>
                  {a.name} · {look.entityName(a.entity)} · {a.currency}
                </option>
              ))}
            </select>
          </label>
          {csv && (
            <>
              <h4 className="fin-psec-title">Columns</h4>
              <div className="fin-form-grid">
                {MAP_FIELDS.map((f) => (
                  <label key={f.key} className="fin-label">
                    {f.label}
                    <select className="ui-input ui-input-small" value={(p.mapping?.[f.key] as string) ?? ""} onChange={(e) => setMap(f.key, e.target.value)}>
                      <option value="">—</option>
                      {(s.headers ?? []).map((h, i) => (
                        <option key={i} value={h || String(i)}>
                          {h || `Column ${i + 1}`}
                        </option>
                      ))}
                    </select>
                  </label>
                ))}
                <label className="fin-label">
                  Dates written as
                  <select className="ui-input ui-input-small" value={p.mapping?.date_format ?? ""} onChange={(e) => setMap("date_format", e.target.value)}>
                    <option value="">Detect</option>
                    {DATE_FORMATS.map((f) => (
                      <option key={f}>{f}</option>
                    ))}
                  </select>
                </label>
                <label className="fin-label">
                  Decimal mark
                  <select className="ui-input ui-input-small" value={p.mapping?.decimal ?? ""} onChange={(e) => setMap("decimal", e.target.value)}>
                    <option value="">Detect</option>
                    <option value=".">Point: 1,234.56</option>
                    <option value=",">Comma: 1 234,56</option>
                  </select>
                </label>
              </div>
              {pv && (
                <>
                  <p className={pv.bad ? "ui-danger-text" : "ui-faint"}>
                    {pv.bad ? `${plural(pv.bad, "row does", "rows do")} not read with these columns. ` : ""}
                    {pv.from && `${day(pv.from)} – ${day(pv.to)} · `}in {money(pv.inflow, acc?.currency ?? "")} · out {money(pv.outflow, acc?.currency ?? "")}
                  </p>
                  <div className="fin-scroll">
                    <table className="fin-table fin-table-list">
                      <thead>
                        <tr>
                          <th scope="col">Date</th>
                          <th scope="col" className="fin-num">
                            Amount
                          </th>
                          <th scope="col">Counterparty</th>
                          <th scope="col">Description</th>
                          <th scope="col" className="fin-num">
                            Balance
                          </th>
                        </tr>
                      </thead>
                      <tbody>
                        {pv.rows.map((r, i) => (
                          <tr key={i} className={r.problems.length ? "fin-row-bad" : undefined} title={r.problems.join(" ")}>
                            <th scope="row">{r.date ? day(r.date) : <span className="fin-neg">?</span>}</th>
                            <td className="fin-num">{r.amount ? <Amount value={r.amount} currency={r.currency} /> : <span className="fin-neg">?</span>}</td>
                            <td>{r.counterparty}</td>
                            <td className="ui-ellipsis">{r.description}</td>
                            <td className="fin-num">{r.balance && <Amount value={r.balance} currency={r.currency} />}</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                </>
              )}
            </>
          )}
        </>
      )}
      <div className="fin-panel-actions">
        <button type="button" className="ui-btn" onClick={cancel}>
          {blocked ? "Close" : "Cancel"}
        </button>
        {!blocked && (
          <button type="button" className="ui-btn ui-btn-primary" disabled={!p.account || (!!pv && pv.bad > 0 && pv.bad === (s.rows?.length ?? 0))} onClick={run}>
            Import
          </button>
        )}
      </div>
    </section>
  );
}

function ResultView({ r }: { r: ImportResult }) {
  const { navigate, look } = useFin();
  const i = r.import;
  const gap = i.has_balances ? balanceGap(i.opening, i.movements, i.closing) : "0";
  return (
    <section className="fin-psec fin-result" role="status">
      <h3 className="ui-h3">
        <Icon name="check" size={16} /> {plural(r.added.length, "line")} added to {look.accountName(i.account)}
        {r.duplicates ? `, ${plural(r.duplicates, "duplicate")} skipped` : ""}
      </h3>
      {!d.isZero(gap) && (
        <dl className="fin-dl fin-mismatch">
          <div className="fin-dl-row">
            <dt>Opening balance</dt>
            <dd>
              <Amount value={i.opening} currency={i.currency} />
            </dd>
          </div>
          <div className="fin-dl-row">
            <dt>Movements in the file</dt>
            <dd>
              <Amount value={i.movements} currency={i.currency} plus />
            </dd>
          </div>
          <div className="fin-dl-row">
            <dt>Closing balance on the statement</dt>
            <dd>
              <Amount value={i.closing} currency={i.currency} />
            </dd>
          </div>
          <div className="fin-dl-row fin-neg">
            <dt>The statement does not add up by</dt>
            <dd>
              <Amount value={gap} currency={i.currency} plus />
            </dd>
          </div>
        </dl>
      )}
      {i.problem && <p className="ui-danger-text">{i.problem}</p>}
      {r.added.length > 0 && (
        <button type="button" className="ui-btn ui-btn-small ui-btn-primary" onClick={() => navigate(`/review?entity=${encodeURIComponent(i.entity)}`)}>
          Review the new lines
        </button>
      )}
    </section>
  );
}

function ImportList({ imports, onRemove }: { imports: Import[]; onRemove: (i: Import) => void }) {
  const { look, canWrite } = useFin();
  if (imports.length === 0) return <p className="ui-faint fin-pad">No statements imported yet.</p>;
  const sorted = [...imports].sort((a, b) => b.at.localeCompare(a.at));
  return (
    <table className="fin-table fin-table-list">
      <thead>
        <tr>
          <th scope="col">File</th>
          <th scope="col">Account</th>
          <th scope="col">Period</th>
          <th scope="col" className="fin-num">
            Lines
          </th>
          <th scope="col">Balances</th>
          <th scope="col">Imported</th>
          <th scope="col">
            <span className="ui-visually-hidden">Actions</span>
          </th>
        </tr>
      </thead>
      <tbody>
        {sorted.map((i) => {
          const gap = i.has_balances ? balanceGap(i.opening, i.movements, i.closing) : "0";
          return (
            <tr key={i.id}>
              <th scope="row">
                {i.doc ? (
                  <a className="ui-link" href={api.documentURL(i.doc)} target="_blank" rel="noreferrer">
                    {i.file_name}
                  </a>
                ) : (
                  i.file_name
                )}
                <div className="ui-faint">{FORMAT_LABEL[i.format] ?? i.format}</div>
              </th>
              <td>{look.accountName(i.account)}</td>
              <td>
                {day(i.from)} – {day(i.to)}
              </td>
              <td className="fin-num ui-tnum">
                {i.added}
                {i.duplicates ? <span className="ui-faint"> +{i.duplicates} dup.</span> : null}
              </td>
              <td>
                {!i.has_balances ? (
                  <span className="ui-faint">Not in the file</span>
                ) : d.isZero(gap) ? (
                  <Badge tone="success">Add up</Badge>
                ) : (
                  <Badge tone="danger">Off by {money(gap, i.currency)}</Badge>
                )}
              </td>
              <td>
                {day(i.at.slice(0, 10))} · {i.by}
              </td>
              <td>
                {canWrite && (
                  <button type="button" className="ui-link-btn" onClick={() => onRemove(i)}>
                    Remove
                  </button>
                )}
              </td>
            </tr>
          );
        })}
      </tbody>
    </table>
  );
}
