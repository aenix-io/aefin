// The transaction panel over a list (/txns/{id}, and "o" in Review): the
// bank's data, the three amounts with their rates, the split (editable in
// place), the counterparty, the transfer pair, the chain, the invoices it
// pays, its documents, the note, its history, and the lock of a closed
// month with "Add an adjustment".

import { useEffect, useRef, useState } from "react";

import { Badge, Chip, EmptyState, ErrorState, Icon, OptionList, PeekPanel, Popover, Select, Skeleton, useShortcut, type Option } from "@kit";

import { api, errorText } from "../api";
import * as d from "../dec";
import { day, money, pct } from "../fmt";
import { Amount } from "../parts/Amount";
import { CategoryButton, DimChips } from "../parts/pickers";
import { SplitEditor } from "../parts/SplitEditor";
import { confidenceText, confidenceTone, sourceText } from "../parts/rules";
import { DropZone, ReasonDialog } from "../parts/ui";
import { href } from "../routes";
import { useFin, useLoad, useWrite } from "../store";
import type { InvoiceRow, Split, Txn, TxnDetail } from "../types";

export const STATUS_LABEL: Record<string, string> = { new: "New", suggested: "Suggested", confirmed: "Confirmed" };
export const STATUS_TONE: Record<string, "neutral" | "accent" | "success"> = { new: "neutral", suggested: "accent", confirmed: "success" };
export const PAIR_LABEL: Record<string, string> = { transfer: "Transfer between own accounts", exchange: "Currency exchange", intercompany: "Intercompany payment", crypto: "Crypto purchase or sale" };
export const MEANING_LABEL: Record<string, string> = { service: "Service: revenue of one, expense of the other", loan: "Loan", capital: "Equity contribution", repayment: "Repayment" };

export interface TxnPanelProps {
  id: string;
  onClose: () => void;
  onPrev?: () => void;
  onNext?: () => void;
  position?: string;
  /** onChanged: the line changed (the list updates its row). */
  onChanged?: (t: Txn) => void;
}

export function TxnPanel({ id, onClose, onPrev, onNext, position, onChanged }: TxnPanelProps) {
  const { tick, look } = useFin();
  const load = useLoad(() => api.txn(id), [id, tick]);
  const t = load.data?.txn;
  const title = t ? t.counterparty || t.description || "Transaction" : "Transaction";
  return (
    <PeekPanel
      title={title}
      label={title}
      subtitle={t ? `${day(t.date)} · ${look.accountName(t.account)}` : undefined}
      onClose={onClose}
      onPrev={onPrev}
      onNext={onNext}
      position={position}
    >
      {load.data ? (
        <TxnBody detail={load.data} reload={() => void load.reload()} set={(fn) => load.set(fn)} onChanged={onChanged} />
      ) : load.error ? (
        <ErrorState text={errorText(load.error)} onRetry={() => void load.reload()} />
      ) : (
        <Skeleton shape="text" count={8} />
      )}
    </PeekPanel>
  );
}

function TxnBody({ detail, reload, set, onChanged }: { detail: TxnDetail; reload: () => void; set: (fn: (d: TxnDetail) => TxnDetail) => void; onChanged?: (t: Txn) => void }) {
  const { look, canWrite, canAdmin, navigate, entity } = useFin();
  const write = useWrite();
  const t = detail.txn;
  const ent = look.entity.get(t.entity);
  const [splitting, setSplitting] = useState(false);
  const [adjusting, setAdjusting] = useState(false);
  const locked = detail.locked;
  const editable = canWrite && !locked && (t.status !== "confirmed" || canAdmin);

  useShortcut("s", () => editable && setSplitting(true), { label: "Split the line", group: "Transaction", enabled: editable && !splitting });

  const setTxn = (n: Txn) => {
    set((dd) => ({ ...dd, txn: n }));
    onChanged?.(n);
  };
  const putSplits = (splits: Split[], label: string) => {
    const before = t;
    void write({
      label,
      apply: () => setTxn({ ...t, splits }),
      rollback: () => setTxn(before),
      call: () => api.putTxn(t.id, { version: t.version, splits }),
      onDone: (r) => setTxn(r.txn),
      onUndone: reload,
      reapply: async (cur) => {
        const r = await api.putTxn(t.id, { version: (cur as Txn).version, splits });
        setTxn(r.txn);
      },
    });
  };

  return (
    <div className="fin-panel-body">
      {locked && (
        <p className="fin-lock">
          <Icon name="lock" size={14} /> The month is closed, so this line does not change.
          {canWrite && (
            <button type="button" className="ui-link-btn" onClick={() => setAdjusting(true)}>
              Add an adjustment
            </button>
          )}
        </p>
      )}
      <section className="fin-psec">
        <div className="fin-amount-big">
          <Amount value={t.amount} currency={t.currency} />
          <Badge tone={STATUS_TONE[t.status]}>{STATUS_LABEL[t.status] ?? t.status}</Badge>
          {t.adjustment && <Badge tone="warning">Adjustment</Badge>}
        </div>
        <dl className="fin-dl">
          {t.currency !== ent?.currency && ent && (
            <Row label={`In ${ent.currency}`}>
              <Amount value={t.entity_amount} currency={ent.currency} /> <span className="ui-faint">at {t.fx.entity_rate}</span>
            </Row>
          )}
          {t.currency !== "USD" && (
            <Row label="In USD">
              <Amount value={t.usd_amount} currency="USD" /> <span className="ui-faint">at {t.fx.usd_rate}</span>
            </Row>
          )}
          {(t.currency !== "USD" || t.currency !== ent?.currency) && (
            <Row label="Rate">
              {t.fx.source ? `${t.fx.source.toUpperCase()} of ${day(t.fx.date || t.date)}` : "—"}
            </Row>
          )}
          {t.orig_amount && !d.isZero(t.orig_amount) && (
            <Row label="Instructed">
              <Amount value={t.orig_amount} currency={t.orig_currency ?? ""} />
            </Row>
          )}
        </dl>
      </section>

      <section className="fin-psec">
        <h3 className="fin-psec-title">Bank data</h3>
        <dl className="fin-dl">
          <Row label="Date">
            {day(t.date)}
            {t.value_date && t.value_date !== t.date ? ` (value ${day(t.value_date)})` : ""}
          </Row>
          <Row label="Account">{look.accountName(t.account)}</Row>
          {t.counterparty && <Row label="Counterparty">{t.counterparty}</Row>}
          {t.counterparty_account && <Row label="Their account">{t.counterparty_account}</Row>}
          {t.description && <Row label="Description">{t.description}</Row>}
          {t.reference && <Row label="Reference">{t.reference}</Row>}
          {(t.vs || t.ks || t.ss) && <Row label="Symbols">{[t.vs && `VS ${t.vs}`, t.ks && `KS ${t.ks}`, t.ss && `SS ${t.ss}`].filter(Boolean).join(" · ")}</Row>}
          {t.tx_hash && <Row label="Tx hash">{t.tx_hash}</Row>}
          {t.bank_id && <Row label="Bank id">{t.bank_id}</Row>}
        </dl>
      </section>

      <section className="fin-psec">
        <h3 className="fin-psec-title">
          Split
          {t.suggestion && t.status !== "confirmed" && t.splits.some((s) => s.category) && (
            <span className="fin-suggest">
              {sourceText(t.suggestion, new Map())} <Badge tone={confidenceTone(t.suggestion.confidence)}>{confidenceText(t.suggestion.confidence)}</Badge>
            </span>
          )}
        </h3>
        {t.suggestion?.why && t.status !== "confirmed" && <p className="ui-faint fin-why">{t.suggestion.why}</p>}
        {splitting ? (
          <SplitEditor
            total={t.amount}
            currency={t.currency}
            splits={t.splits}
            onCancel={() => setSplitting(false)}
            onSave={(splits) => {
              setSplitting(false);
              putSplits(splits, "Split saved");
            }}
          />
        ) : (
          <>
            <ul className="fin-splits">
              {t.splits.map((s, i) => (
                <li key={i}>
                  <Amount value={s.amount} currency={t.currency} />
                  {t.splits.length === 1 && editable ? (
                    <CategoryButton value={s.category} onChange={(c) => putSplits([{ ...s, amount: t.amount, category: c }], "Category set")} />
                  ) : (
                    <span>{look.catLabel(s.category) || <span className="ui-placeholder">No category</span>}</span>
                  )}
                  {s.share && !d.isZero(s.share) && <span className="ui-faint">{pct(s.share)}</span>}
                  <DimChips dims={s.dims} />
                  {s.memo && <span className="ui-faint">{s.memo}</span>}
                </li>
              ))}
            </ul>
            {editable && (
              <button type="button" className="ui-btn ui-btn-small" onClick={() => setSplitting(true)} title="Split the line (S)">
                <Icon name="split" size={14} /> {t.splits.length > 1 ? "Edit the split" : "Split"}
              </button>
            )}
          </>
        )}
      </section>

      <CounterpartySection t={t} editable={canWrite && !locked} setTxn={setTxn} reload={reload} />
      <PairSection detail={detail} reload={reload} />
      <ChainSection detail={detail} />
      <InvoiceSection detail={detail} reload={reload} />
      <DocsSection detail={detail} reload={reload} />
      <NoteSection t={t} editable={canWrite && !locked} setTxn={setTxn} reload={reload} />

      {detail.history.length > 0 && (
        <section className="fin-psec">
          <h3 className="fin-psec-title">History</h3>
          <ol className="fin-history">
            {detail.history.map((h, i) => (
              <li key={i}>
                <span>{h.summary}</span>
                <span className="ui-faint">
                  {h.actor} · {day(h.at)}
                </span>
              </li>
            ))}
          </ol>
        </section>
      )}
      <p className="fin-panel-links">
        <a
          className="ui-link"
          href={href("/txns", { entity: entity || undefined, counterparty: t.counterparty_id || undefined, q: t.counterparty_id ? undefined : t.counterparty })}
          onClick={(e) => {
            e.preventDefault();
            navigate(href("/txns", { entity: entity || undefined, counterparty: t.counterparty_id || undefined, q: t.counterparty_id ? undefined : t.counterparty }));
          }}
        >
          Other lines of this counterparty
        </a>
      </p>
      <AdjustmentDialog open={adjusting} onClose={() => setAdjusting(false)} txn={t} />
    </div>
  );
}

function Row({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="fin-dl-row">
      <dt>{label}</dt>
      <dd>{children}</dd>
    </div>
  );
}

function CounterpartySection({ t, editable, setTxn, reload }: { t: Txn; editable: boolean; setTxn: (t: Txn) => void; reload: () => void }) {
  const { meta, look, reloadMeta } = useFin();
  const write = useWrite();
  const options: Option[] = meta.counterparties.map((c) => ({ value: c.id, label: c.name, hint: c.aliases?.slice(0, 2).join(", ") }));
  const link = (id: string | null) => {
    const before = t;
    void write({
      label: id ? `Counterparty set to ${look.counterparty.get(id)?.name ?? "the new one"}` : "Counterparty removed",
      apply: () => setTxn({ ...t, counterparty_id: id ?? "" }),
      rollback: () => setTxn(before),
      call: () => api.putTxn(t.id, { version: t.version, counterparty_id: id ?? "" }),
      onDone: (r) => setTxn(r.txn),
      onUndone: reload,
    });
  };
  return (
    <section className="fin-psec">
      <h3 className="fin-psec-title">Counterparty</h3>
      {editable ? (
        <Select
          options={options}
          value={t.counterparty_id || null}
          label="Counterparty"
          placeholder={t.counterparty ? `Link “${t.counterparty}”` : "Choose a counterparty"}
          clearable
          onChange={link}
          onCreate={async (name) => {
            try {
              const r = await api.saveCounterparty({ id: "", name, aliases: t.counterparty && t.counterparty !== name ? [t.counterparty] : [], accounts: t.counterparty_account ? [t.counterparty_account] : [] }, true);
              await reloadMeta();
              link(r.counterparty.id);
            } catch (e) {
              reload();
              throw e;
            }
          }}
        />
      ) : (
        <p>{look.counterparty.get(t.counterparty_id ?? "")?.name ?? (t.counterparty || "Not linked")}</p>
      )}
    </section>
  );
}

function PairSection({ detail, reload }: { detail: TxnDetail; reload: () => void }) {
  const { canWrite, look, navigate, entity } = useFin();
  const write = useWrite();
  const p = detail.pair;
  const other = p ? (p.out === detail.txn.id ? p.in : p.out) : "";
  const [leg, setLeg] = useState<Txn | null>(null);
  useEffect(() => {
    setLeg(null);
    if (other) void api.txn(other).then((r) => setLeg(r.txn)).catch(() => undefined);
  }, [other]);
  const proposals = detail.proposals?.pairs ?? [];
  if (!p && proposals.length === 0) {
    return null;
  }
  return (
    <section className="fin-psec">
      <h3 className="fin-psec-title">Transfer pair</h3>
      {p ? (
        <>
          <p>
            {PAIR_LABEL[p.kind] ?? p.kind}
            {p.meaning ? ` · ${MEANING_LABEL[p.meaning] ?? p.meaning}` : ""}
          </p>
          <dl className="fin-dl">
            <Row label={p.out === detail.txn.id ? "Arrived as" : "Left as"}>
              {leg ? (
                <a
                  className="ui-link"
                  href={href(`/txns/${encodeURIComponent(leg.id)}`, { entity: entity || undefined })}
                  onClick={(e) => {
                    e.preventDefault();
                    navigate(href(`/txns/${encodeURIComponent(leg.id)}`, { entity: entity || undefined }));
                  }}
                >
                  <Amount value={leg.amount} currency={leg.currency} /> · {look.accountName(leg.account)} · {day(leg.date)}
                </a>
              ) : (
                <span className="ui-faint">Loading the other leg…</span>
              )}
            </Row>
            {p.fee && !d.isZero(p.fee) && (
              <Row label="Fee">
                <Amount value={p.fee} currency="USD" />
              </Row>
            )}
            {p.fx_diff && !d.isZero(p.fx_diff) && (
              <Row label="Exchange difference">
                <Amount value={p.fx_diff} currency="USD" />
              </Row>
            )}
            {p.rate && !d.isZero(p.rate) && <Row label="Executed rate">{p.rate}</Row>}
          </dl>
          {canWrite && !detail.locked && (
            <button
              type="button"
              className="ui-btn ui-btn-small"
              onClick={() =>
                void write({
                  label: "Pair removed",
                  call: () => api.unpair(p.id),
                  onDone: reload,
                  onUndone: reload,
                })
              }
            >
              Unpair
            </button>
          )}
        </>
      ) : (
        <ul className="fin-proposals">
          {proposals.map((pp) => (
            <li key={`${pp.out}-${pp.in}`}>
              <span>
                {PAIR_LABEL[pp.kind] ?? pp.kind}: {pp.reason} <Badge tone={pp.score >= 0.9 ? "success" : "warning"}>{pct(pp.score)}</Badge>
              </span>
              {canWrite && !detail.locked && (
                <button type="button" className="ui-btn ui-btn-small" onClick={() => void write({ label: "Pair made", call: () => api.pair({ out: pp.out, in: pp.in, kind: pp.kind, meaning: pp.meaning }), onDone: reload, onUndone: reload })}>
                  Pair them
                </button>
              )}
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

function ChainSection({ detail }: { detail: TxnDetail }) {
  const { canWrite, navigate, entity } = useFin();
  const write = useWrite();
  const c = detail.chain;
  const t = detail.txn;
  const open = (id: string) => navigate(href("/txns", { view: "chains", chain: id, entity: entity || undefined }));
  if (!c && (!canWrite || d.sign(t.amount) >= 0)) {
    return null;
  }
  return (
    <section className="fin-psec">
      <h3 className="fin-psec-title">Chain</h3>
      {c ? (
        <p>
          {c.name}: {c.links.length} {c.links.length === 1 ? "recipient" : "recipients"}{" "}
          <button type="button" className="ui-link-btn" onClick={() => open(c.id)}>
            Open the chain
          </button>
        </p>
      ) : (
        <button
          type="button"
          className="ui-btn ui-btn-small"
          onClick={() =>
            void write({
              label: "Chain created",
              call: () => api.saveChain({ id: "", name: t.counterparty || t.description || "Chain", source: [t.id], intermediary: t.counterparty_id || undefined, links: [] }, true),
              onDone: (r) => open(r.chain.id),
            })
          }
        >
          <Icon name="branch" size={14} /> Follow this payment to its recipients
        </button>
      )}
    </section>
  );
}

function InvoiceSection({ detail, reload }: { detail: TxnDetail; reload: () => void }) {
  const { canWrite } = useFin();
  const write = useWrite();
  const t = detail.txn;
  const inv = new Map(detail.invoices.map((i) => [i.id, i]));
  const matches = detail.proposals?.matches ?? [];
  const btn = useRef<HTMLButtonElement>(null);
  const [picking, setPicking] = useState(false);
  const [open, setOpen] = useState<InvoiceRow[] | null>(null);
  const [chosen, setChosen] = useState<InvoiceRow | null>(null);
  const [amount, setAmount] = useState("");
  useEffect(() => {
    if (picking && open === null) {
      void api
        .invoices({ entity: t.entity, direction: d.sign(t.amount) > 0 ? "issued" : "received" })
        .then((list) => setOpen(list.filter((i) => !d.isZero(i.state.outstanding))))
        .catch(() => setOpen([]));
    }
  }, [picking, open, t.entity, t.amount]);
  if (!detail.allocations.length && !matches.length && !canWrite) {
    return null;
  }
  const allocate = (invoice: string, amt: string, label: string) => void write({ label, call: () => api.allocate({ txn: t.id, invoice, amount: amt }), onDone: reload, onUndone: reload });
  return (
    <section className="fin-psec">
      <h3 className="fin-psec-title">Invoices</h3>
      {detail.allocations.length > 0 && (
        <ul className="fin-list">
          {detail.allocations.map((a) => {
            const i = inv.get(a.invoice);
            return (
              <li key={a.id}>
                <span>{i ? `${i.number}` : a.invoice}</span>
                <Amount value={a.amount} currency={i?.currency ?? t.currency} />
                {a.fx_diff && !d.isZero(a.fx_diff) && (
                  <span className="ui-faint">
                    FX <Amount value={a.fx_diff} currency="" />
                  </span>
                )}
                {canWrite && !detail.locked && (
                  <button type="button" className="ui-link-btn" onClick={() => void write({ label: "Payment unlinked from the invoice", call: () => api.unallocate(a.id), onDone: reload, onUndone: reload })}>
                    Unlink
                  </button>
                )}
              </li>
            );
          })}
        </ul>
      )}
      {matches.length > 0 && (
        <ul className="fin-proposals">
          {matches.map((m, k) => (
            <li key={k}>
              <span>
                {m.invoices.map((id) => inv.get(id)?.number ?? id).join(", ")}: {m.reason} <Badge tone={m.score >= 0.9 ? "success" : "warning"}>{pct(m.score)}</Badge>
              </span>
              {canWrite && !detail.locked && (
                <button
                  type="button"
                  className="ui-btn ui-btn-small"
                  onClick={() =>
                    void write({
                      label: "Payment matched to the invoice",
                      call: () => Promise.all(m.invoices.map((id, j) => api.allocate({ txn: t.id, invoice: id, amount: m.amounts[j] }))),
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
      )}
      {canWrite && !detail.locked && (
        <>
          <button ref={btn} type="button" className="ui-btn ui-btn-small" onClick={() => setPicking(true)}>
            <Icon name="link" size={14} /> Link to an invoice
          </button>
          <Popover open={picking} onClose={() => { setPicking(false); setChosen(null); }} anchor={btn} label="Invoice" width={340} className="ui-select-pop">
            {!chosen ? (
              open === null ? (
                <Skeleton shape="text" count={3} />
              ) : (
                <OptionList
                  options={open.map((i) => ({ value: i.id, label: `${i.number} · ${money(i.state.outstanding, i.currency)}`, hint: `Due ${day(i.due_date)}` }))}
                  selected={[]}
                  onPick={(id) => {
                    const i = open.find((x) => x.id === id) ?? null;
                    setChosen(i);
                    if (i) setAmount(d.cmp(d.abs(i.state.outstanding), d.abs(t.amount)) < 0 || i.currency !== t.currency ? d.abs(i.state.outstanding) : d.abs(t.amount));
                  }}
                  onClose={() => undefined}
                  label="Invoice"
                  placeholder="Find an open invoice…"
                />
              )
            ) : (
              <form
                className="fin-pop-form"
                onSubmit={(e) => {
                  e.preventDefault();
                  const v = d.parseTyped(amount);
                  if (!v) return;
                  allocate(chosen.id, d.abs(v), `Payment linked to ${chosen.number}`);
                  setPicking(false);
                  setChosen(null);
                }}
              >
                <label className="fin-label" htmlFor="fin-alloc-amt">
                  Amount of {chosen.number} this payment settles, {chosen.currency}
                </label>
                <input id="fin-alloc-amt" className="ui-input" value={amount} autoFocus inputMode="decimal" onChange={(e) => setAmount(e.target.value)} />
                <button type="submit" className="ui-btn ui-btn-primary ui-btn-small">
                  Link
                </button>
              </form>
            )}
          </Popover>
        </>
      )}
    </section>
  );
}

function DocsSection({ detail, reload }: { detail: TxnDetail; reload: () => void }) {
  const { canWrite } = useFin();
  const write = useWrite();
  const t = detail.txn;
  return (
    <section className="fin-psec">
      <h3 className="fin-psec-title">Documents</h3>
      {detail.documents.length ? (
        <ul className="fin-list">
          {detail.documents.map((doc) => (
            <li key={doc.id}>
              <a className="ui-link" href={api.documentURL(doc.id)} target="_blank" rel="noreferrer">
                <Icon name="file" size={14} /> {doc.file_name}
              </a>
              <Chip hue="gray">{doc.kind}</Chip>
            </li>
          ))}
        </ul>
      ) : (
        <p className="ui-faint">No documents.</p>
      )}
      {canWrite && (
        <DropZone
          label="Drop a receipt or an invoice here"
          onFiles={(files) => {
            for (const f of files) {
              void write({ label: `${f.name} attached`, call: () => api.uploadDocument(f, "receipt", { entity: t.entity, link_txn: t.id }), onDone: reload, onUndone: reload });
            }
          }}
          multiple
        />
      )}
    </section>
  );
}

function NoteSection({ t, editable, setTxn, reload }: { t: Txn; editable: boolean; setTxn: (t: Txn) => void; reload: () => void }) {
  const write = useWrite();
  const [note, setNote] = useState(t.note ?? "");
  useEffect(() => setNote(t.note ?? ""), [t.id, t.note]);
  const dirty = note !== (t.note ?? "");
  const save = () => {
    const before = t;
    void write({
      label: "Note saved",
      apply: () => setTxn({ ...t, note }),
      rollback: () => setTxn(before),
      call: () => api.putTxn(t.id, { version: t.version, note }),
      onDone: (r) => setTxn(r.txn),
      onUndone: reload,
    });
  };
  if (!editable && !t.note) return null;
  return (
    <section className="fin-psec">
      <h3 className="fin-psec-title">Note</h3>
      {editable ? (
        <>
          <textarea
            className="ui-input"
            rows={2}
            aria-label="Note"
            value={note}
            onChange={(e) => setNote(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
                e.preventDefault();
                save();
              }
            }}
          />
          {dirty && (
            <button type="button" className="ui-btn ui-btn-small ui-btn-primary" onClick={save}>
              Save the note
            </button>
          )}
        </>
      ) : (
        <p className="ui-multiline">{t.note}</p>
      )}
    </section>
  );
}

/** AdjustmentDialog: a line added to a closed month, with its reason. */
export function AdjustmentDialog({ open, onClose, txn }: { open: boolean; onClose: () => void; txn: Txn }) {
  const { bump } = useFin();
  const write = useWrite();
  const [amount, setAmount] = useState("");
  const [category, setCategory] = useState(txn.splits[0]?.category ?? "");
  const [desc, setDesc] = useState(`Adjustment of ${txn.counterparty || txn.description || txn.id}`);
  return (
    <ReasonDialog
      open={open}
      onClose={onClose}
      title="Add an adjustment"
      label="Why the closed month needs this adjustment"
      action="Add the adjustment"
      onSubmit={async (reason) => {
        const v = d.parseTyped(amount);
        if (!v) throw new Error("Type the amount of the adjustment.");
        await write({
          label: "Adjustment added",
          call: () => api.addTxn({ entity: txn.entity, account: txn.account, date: txn.date, amount: v, currency: txn.currency, description: desc, counterparty_id: txn.counterparty_id, splits: [{ amount: v, category }], reason }),
          onDone: bump,
          onUndone: bump,
        });
      }}
    >
      <div className="fin-form-grid">
        <label className="fin-label">
          Amount, {txn.currency} (money out is negative)
          <input className="ui-input" inputMode="decimal" value={amount} onChange={(e) => setAmount(e.target.value)} />
        </label>
        <label className="fin-label">
          Description
          <input className="ui-input" value={desc} onChange={(e) => setDesc(e.target.value)} />
        </label>
        <div className="fin-label">
          Category
          <CategoryButton value={category} onChange={setCategory} />
        </div>
      </div>
    </ReasonDialog>
  );
}

/** NoDetail: the panel's place when nothing is open. */
export function NoDetail() {
  return <EmptyState icon="money" text="Choose a line to see its details." />;
}
