// Invoices: issued and received, with the status the server derives from
// payments and dates. Above the list, what is owed by age (not yet due,
// 1–30, 31–60, 61–90, over 90 days) per currency and the days customers
// take to pay. ISDOC files and PDFs with an embedded ISDOC are read here; a
// plain PDF is read by Claude. /invoices/{id} opens the invoice with its
// lines (service period and the recurring mark are editable), payments and
// proposed matches.

import { useMemo, useState } from "react";

import { Badge, DataTable, EmptyState, ErrorState, PeekPanel, Skeleton, Tabs, type Column, type FieldEnv, type Row, type SavedView } from "@kit";

import { api, ApiError, errorText } from "../api";
import * as d from "../dec";
import { day, days, money, pct, plural } from "../fmt";
import { Amount } from "../parts/Amount";
import { DropZone, LoadView, PageHead } from "../parts/ui";
import { href } from "../routes";
import { useFin, useLoad, useWrite } from "../store";
import type { Invoice, InvoiceDetail, InvoiceRow } from "../types";
import { ageing, BUCKET_LABEL, BUCKETS, dso } from "./invoicelogic";

export const INVOICE_STATUS: Record<string, { label: string; color: string }> = {
  draft: { label: "Draft", color: "gray" },
  open: { label: "Open", color: "blue" },
  partial: { label: "Partly paid", color: "yellow" },
  paid: { label: "Paid", color: "green" },
  overdue: { label: "Overdue", color: "red" },
  written_off: { label: "Written off", color: "gray" },
};

export function Invoices() {
  const { route, entity, tick, navigate } = useFin();
  const dir = (route.query.dir ?? route.query.direction) === "received" ? "received" : "issued";
  const load = useLoad(() => api.invoices({ entity: entity || undefined, direction: dir }), [entity, dir, tick]);
  return (
    <div className="fin-page fin-invoices">
      <PageHead title="Invoices">
        <Tabs
          label="Direction"
          value={dir}
          onChange={(v) => navigate(href("/invoices", { entity: entity || undefined, dir: v === "issued" ? undefined : v }))}
          items={[
            { id: "issued", label: "Issued" },
            { id: "received", label: "Received" },
          ]}
        />
      </PageHead>
      <Upload dir={dir} onDone={() => void load.reload()} />
      <LoadView load={load}>{(rows) => <InvoiceList rows={rows} dir={dir} />}</LoadView>
      {route.id && <InvoicePanel id={route.id} onClose={() => navigate(href("/invoices", route.query))} onChanged={() => void load.reload()} />}
    </div>
  );
}

function Upload({ dir, onDone }: { dir: string; onDone: () => void }) {
  const { canWrite } = useFin();
  const write = useWrite();
  const [claude, setClaude] = useState<string[]>([]);
  if (!canWrite) return null;
  return (
    <DropZone
      label="Drop ISDOC, ISDOCX or PDF invoices here"
      accept=".isdoc,.isdocx,.pdf,.xml"
      multiple
      onFiles={(files) => {
        setClaude([]);
        for (const f of files) {
          void (async () => {
            try {
              const r = await api.uploadInvoice(f, dir);
              await write({ label: `Invoice ${r.invoice.number} added`, call: async () => r, onDone, onUndone: onDone });
            } catch (e) {
              if (e instanceof ApiError && e.code === "needsClaude") {
                setClaude((c) => [...c, f.name]);
              } else {
                await write({ label: `${f.name} was not read`, call: () => Promise.reject(e) });
              }
            }
          })();
        }
      }}
    >
      {claude.length > 0 && (
        <p className="fin-drop-note" role="status">
          {claude.join(", ")}: Claude reads {claude.length === 1 ? "this one" : "these"}: ask Claude to import {claude.length === 1 ? "it" : "them"}.
        </p>
      )}
    </DropZone>
  );
}

function InvoiceList({ rows: all, dir }: { rows: InvoiceRow[]; dir: string }) {
  const { look, today, navigate, route } = useFin();
  const status = route.query.status ?? "";
  const counts = useMemo(() => {
    const m = new Map<string, number>();
    for (const r of all) m.set(r.state.status, (m.get(r.state.status) ?? 0) + 1);
    return m;
  }, [all]);
  const rows = useMemo(() => (status ? all.filter((r) => r.state.status === status) : all), [all, status]);
  const setStatus = (s: string) => navigate(href(route.id ? `/invoices/${encodeURIComponent(route.id)}` : "/invoices", { ...route.query, status: s || undefined }), { replace: true });
  const ages = useMemo(() => ageing(all), [all]);
  const days_ = useMemo(() => dso(all, today), [all, today]);
  const columns: Column[] = useMemo(
    () => [
      { key: "number", label: "Number", type: "text", width: 130, readOnly: true },
      { key: "counterparty", label: dir === "issued" ? "Customer" : "Supplier", type: "text", width: 220, readOnly: true },
      { key: "issue", label: "Issued", type: "date", width: 110, readOnly: true },
      { key: "due", label: "Due", type: "date", width: 110, readOnly: true },
      { key: "total", label: "Total", type: "money", width: 130, readOnly: true },
      { key: "outstanding", label: "Outstanding", type: "money", width: 130, readOnly: true },
      { key: "status", label: "Status", type: "select", width: 120, readOnly: true, options: Object.entries(INVOICE_STATUS).map(([value, s]) => ({ value, label: s.label, color: s.color })) },
      { key: "overdue", label: "Days overdue", type: "number", width: 110, readOnly: true },
      { key: "entity", label: "Entity", type: "text", width: 140, readOnly: true },
    ],
    [dir],
  );
  const [views, setViews] = useState<SavedView[]>(() => [{ id: "all", name: "All invoices", shared: true, isDefault: true, columns: columns.map((c) => ({ key: c.key, width: c.width ?? 140 })), filters: [], sorts: [{ field: "issue", dir: "desc" }] }]);
  const [active, setActive] = useState("all");
  const tableRows: Row[] = useMemo(
    () =>
      rows.map((r) => ({
        id: r.id,
        values: {
          number: r.number,
          counterparty: look.counterparty.get(r.counterparty)?.name || r.counterparty || r.customer || "",
          issue: r.issue_date,
          due: r.due_date,
          total: { amount: Number(r.total), currency: r.currency },
          outstanding: { amount: Number(r.state.outstanding), currency: r.currency },
          status: r.state.status,
          overdue: r.state.days_overdue > 0 ? r.state.days_overdue : null,
          entity: look.entityName(r.entity),
        },
      })),
    [rows, look],
  );
  const env: FieldEnv = useMemo(() => ({ today, currency: "USD", records: [] }), [today]);
  return (
    <>
      {ages.length > 0 && (
        <section className="fin-ageing" aria-label={dir === "issued" ? "Receivables by age" : "Payables by age"}>
          <table className="fin-table">
            <thead>
              <tr>
                <th scope="col" className="fin-sticky">
                  {dir === "issued" ? "Owed to us" : "We owe"}
                </th>
                {BUCKETS.map((b) => (
                  <th key={b} scope="col" className="fin-num">
                    {BUCKET_LABEL[b]}
                  </th>
                ))}
                <th scope="col" className="fin-num">
                  Total
                </th>
              </tr>
            </thead>
            <tbody>
              {ages.map((a) => (
                <tr key={a.currency}>
                  <th scope="row" className="fin-sticky">
                    {a.currency} <span className="ui-faint">· {plural(a.count, "invoice")}</span>
                  </th>
                  {BUCKETS.map((b) => (
                    <td key={b} className={`fin-num${b !== "current" && !d.isZero(a.buckets[b]) ? " fin-neg" : ""}`}>
                      {d.isZero(a.buckets[b]) ? <span className="ui-faint">—</span> : <span className="ui-tnum">{money(a.buckets[b], a.currency)}</span>}
                    </td>
                  ))}
                  <td className="fin-num ui-tnum">
                    <strong>{money(a.total, a.currency)}</strong>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {dir === "issued" && <p className="fin-dso">{days_ === null ? "No invoice was paid in the last year, so the average time customers take to pay (DSO) is not known yet." : <>Customers pay in {days(days_)} on average (DSO).</>}</p>}
        </section>
      )}
      {all.length > 0 && (
        <div className="fin-presets" role="group" aria-label="Status">
          <button type="button" className={`ui-btn ui-btn-small${status ? " ui-btn-ghost" : " fin-on"}`} aria-pressed={!status} onClick={() => setStatus("")}>
            All <span className="ui-faint ui-tnum">{all.length}</span>
          </button>
          {Object.entries(INVOICE_STATUS)
            .filter(([k]) => counts.has(k))
            .map(([k, s]) => (
              <button key={k} type="button" className={`ui-btn ui-btn-small${status === k ? " fin-on" : " ui-btn-ghost"}`} aria-pressed={status === k} onClick={() => setStatus(status === k ? "" : k)}>
                {s.label} <span className="ui-faint ui-tnum">{counts.get(k)}</span>
              </button>
            ))}
        </div>
      )}
      {rows.length === 0 && all.length > 0 ? (
        <p className="ui-faint fin-pad">No invoices with this status.</p>
      ) : rows.length === 0 ? (
        <EmptyState icon="file" text={dir === "issued" ? "No issued invoices yet. Drop ISDOC or PDF files above, or ask Claude to import them." : "No received invoices yet. Drop ISDOC or PDF files above, or ask Claude to import them."} />
      ) : (
        <DataTable
          noun={["invoice", "invoices"]}
          icon="file"
          columns={columns}
          rows={tableRows}
          env={env}
          views={views}
          activeView={active}
          onActiveViewChange={setActive}
          onViewsChange={setViews}
          onCellChange={() => undefined}
          pinned="number"
          openRow={route.id}
          onOpen={(id) => navigate(href(`/invoices/${encodeURIComponent(id)}`, route.query))}
          height={Math.max(320, (typeof window === "undefined" ? 800 : window.innerHeight) - 380)}
        />
      )}
    </>
  );
}

function InvoicePanel({ id, onClose, onChanged }: { id: string; onClose: () => void; onChanged: () => void }) {
  const { tick, look } = useFin();
  const load = useLoad(() => api.invoice(id), [id, tick]);
  const inv = load.data?.invoice;
  const title = inv ? `${inv.number}` : "Invoice";
  return (
    <PeekPanel title={title} label={title} subtitle={inv ? look.counterparty.get(inv.counterparty)?.name ?? inv.counterparty : undefined} onClose={onClose}>
      {load.data ? (
        <InvoiceBody detail={load.data} reload={() => { void load.reload(); onChanged(); }} />
      ) : load.error ? (
        <ErrorState text={errorText(load.error)} onRetry={() => void load.reload()} />
      ) : (
        <Skeleton shape="text" count={8} />
      )}
    </PeekPanel>
  );
}

function InvoiceBody({ detail, reload }: { detail: InvoiceDetail; reload: () => void }) {
  const { look, canWrite, navigate, entity } = useFin();
  const write = useWrite();
  const inv = detail.invoice;
  const st = INVOICE_STATUS[detail.state.status] ?? { label: detail.state.status, color: "gray" };
  const matches = useLoad(() => (d.isZero(detail.state.outstanding) ? Promise.resolve([]) : api.invoiceMatches(inv.id)), [inv.id, detail.state.outstanding]);
  const txns = new Map(detail.txns.map((t) => [t.id, t]));

  const saveLines = (lines: Invoice["lines"], label: string) => {
    const body = { ...inv, lines };
    void write({
      label,
      call: () => api.saveInvoice(body, false),
      onDone: reload,
      onUndone: reload,
      reapply: async (cur) => {
        await api.saveInvoice({ ...(cur as Invoice), lines }, false);
        reload();
      },
    });
  };
  const setStatus = (status: string, label: string) => void write({ label, call: () => api.saveInvoice({ ...inv, status }, false), onDone: reload, onUndone: reload });

  return (
    <div className="fin-panel-body">
      <section className="fin-psec">
        <div className="fin-amount-big">
          <Amount value={inv.total} currency={inv.currency} />
          <Badge tone={st.color === "red" ? "danger" : st.color === "green" ? "success" : st.color === "yellow" ? "warning" : "neutral"}>{st.label}</Badge>
        </div>
        <dl className="fin-dl">
          <div className="fin-dl-row">
            <dt>Entity</dt>
            <dd>{look.entityName(inv.entity)}</dd>
          </div>
          <div className="fin-dl-row">
            <dt>Issued</dt>
            <dd>{day(inv.issue_date)}</dd>
          </div>
          <div className="fin-dl-row">
            <dt>Due</dt>
            <dd className={detail.state.days_overdue > 0 ? "fin-neg" : ""}>
              {day(inv.due_date)}
              {detail.state.days_overdue > 0 ? ` · ${days(detail.state.days_overdue)} overdue` : ""}
            </dd>
          </div>
          {inv.tax_date && (
            <div className="fin-dl-row">
              <dt>Tax point</dt>
              <dd>{day(inv.tax_date)}</dd>
            </div>
          )}
          {inv.vs && (
            <div className="fin-dl-row">
              <dt>Variable symbol</dt>
              <dd>{inv.vs}</dd>
            </div>
          )}
          <div className="fin-dl-row">
            <dt>Paid</dt>
            <dd>
              <Amount value={detail.state.paid} currency={inv.currency} />
              {detail.state.paid_date ? ` on ${day(detail.state.paid_date)}` : ""}
            </dd>
          </div>
          <div className="fin-dl-row">
            <dt>Outstanding</dt>
            <dd>
              <Amount value={detail.state.outstanding} currency={inv.currency} />
            </dd>
          </div>
          {inv.vat_total && !d.isZero(inv.vat_total) && (
            <div className="fin-dl-row">
              <dt>VAT</dt>
              <dd>
                <Amount value={inv.vat_total} currency={inv.currency} />
              </dd>
            </div>
          )}
        </dl>
        {detail.document && (
          <a className="ui-link" href={api.documentURL(detail.document.id)} target="_blank" rel="noreferrer">
            Open {detail.document.file_name}
          </a>
        )}
      </section>

      <section className="fin-psec">
        <h3 className="fin-psec-title">Lines</h3>
        <table className="fin-table fin-table-list">
          <thead>
            <tr>
              <th scope="col">Description</th>
              <th scope="col" className="fin-num">
                Amount
              </th>
              <th scope="col">Service period</th>
              <th scope="col">Recurring</th>
            </tr>
          </thead>
          <tbody>
            {inv.lines.map((l, i) => (
              <tr key={i}>
                <th scope="row">
                  {l.description}
                  {l.category && <div className="ui-faint">{look.catLabel(l.category)}</div>}
                </th>
                <td className="fin-num">
                  <Amount value={l.amount} currency={inv.currency} />
                  {l.vat_rate && !d.isZero(l.vat_rate) && <div className="ui-faint">VAT {pct(l.vat_rate)}</div>}
                </td>
                <td>
                  <span className="fin-range">
                    <input type="date" className="ui-input ui-input-small" aria-label={`Service from, line ${i + 1}`} value={l.service_from ?? ""} disabled={!canWrite} onChange={(e) => saveLines(inv.lines.map((x, k) => (k === i ? { ...x, service_from: e.target.value } : x)), "Service period changed")} />
                    <span aria-hidden="true">–</span>
                    <input type="date" className="ui-input ui-input-small" aria-label={`Service to, line ${i + 1}`} value={l.service_to ?? ""} disabled={!canWrite} onChange={(e) => saveLines(inv.lines.map((x, k) => (k === i ? { ...x, service_to: e.target.value } : x)), "Service period changed")} />
                  </span>
                </td>
                <td>
                  <input type="checkbox" aria-label={`Recurring, line ${i + 1}`} checked={!!l.recurring} disabled={!canWrite} onChange={(e) => saveLines(inv.lines.map((x, k) => (k === i ? { ...x, recurring: e.target.checked } : x)), e.target.checked ? "Line marked recurring" : "Line marked one-off")} />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </section>

      <section className="fin-psec">
        <h3 className="fin-psec-title">Payments</h3>
        {detail.allocations.length === 0 ? (
          <p className="ui-faint">No payment is linked.</p>
        ) : (
          <ul className="fin-list">
            {detail.allocations.map((a) => {
              const t = txns.get(a.txn);
              return (
                <li key={a.id}>
                  <a
                    className="ui-link"
                    href={href(`/txns/${encodeURIComponent(a.txn)}`, { entity: entity || undefined })}
                    onClick={(e) => {
                      e.preventDefault();
                      navigate(href(`/txns/${encodeURIComponent(a.txn)}`, { entity: entity || undefined }));
                    }}
                  >
                    {t ? `${day(t.date)} · ${look.accountName(t.account)}` : a.txn}
                  </a>
                  <Amount value={a.amount} currency={inv.currency} />
                  {a.fee && !d.isZero(a.fee) && <span className="ui-faint">fee {money(a.fee, inv.currency)}</span>}
                  {a.fx_diff && !d.isZero(a.fx_diff) && <span className="ui-faint">FX {money(a.fx_diff, look.entity.get(inv.entity)?.currency ?? "")}</span>}
                  {canWrite && (
                    <button type="button" className="ui-link-btn" onClick={() => void write({ label: "Payment unlinked", call: () => api.unallocate(a.id), onDone: reload, onUndone: reload })}>
                      Unlink
                    </button>
                  )}
                </li>
              );
            })}
          </ul>
        )}
        {(matches.data ?? []).length > 0 && (
          <>
            <h4 className="fin-label">Proposed</h4>
            <ul className="fin-proposals">
              {(matches.data ?? []).map((m, k) => (
                <li key={k}>
                  <span>
                    {m.reason} <Badge tone={m.score >= 0.9 ? "success" : "warning"}>{pct(m.score)}</Badge>
                  </span>
                  {canWrite && (
                    <button
                      type="button"
                      className="ui-btn ui-btn-small"
                      onClick={() =>
                        void write({
                          label: "Payment matched",
                          call: () => Promise.all(m.invoices.map((iid, j) => api.allocate({ txn: m.txn, invoice: iid, amount: m.amounts[j] }))),
                          onDone: reload,
                          onUndone: reload,
                        })
                      }
                    >
                      Match
                    </button>
                  )}
                </li>
              ))}
            </ul>
          </>
        )}
      </section>
      {canWrite && (
        <div className="fin-panel-actions">
          {inv.status === "draft" && (
            <button type="button" className="ui-btn ui-btn-small" onClick={() => setStatus("open", "Invoice issued")}>
              Mark as issued
            </button>
          )}
          {detail.state.status !== "paid" && detail.state.status !== "written_off" && inv.status !== "draft" && (
            <button type="button" className="ui-btn ui-btn-small" onClick={() => setStatus("written_off", "Invoice written off")}>
              Write off
            </button>
          )}
          {inv.status === "written_off" && (
            <button type="button" className="ui-btn ui-btn-small" onClick={() => setStatus("open", "Invoice reopened")}>
              Reopen
            </button>
          )}
          <button
            type="button"
            className="ui-btn ui-btn-small ui-btn-ghost"
            onClick={() =>
              void write({
                label: `Invoice ${inv.number} deleted`,
                call: () => api.deleteInvoice(inv.id),
                onDone: () => navigate(href("/invoices", { entity: entity || undefined })),
              })
            }
          >
            Delete
          </button>
        </div>
      )}
    </div>
  );
}
