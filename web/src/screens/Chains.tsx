// Chains: a company payment followed to the people it finally reached. The
// list shows every chain with what was delivered; a chain opens with its
// source payments, the intermediary, each recipient (person, amount,
// currency, USD, date, purpose and the evidence: a transaction hash with an
// explorer link, or a statement or receipt) and the summary of what
// arrived and what the intermediary kept.

import { useEffect, useRef, useState } from "react";

import { EmptyState, ErrorState, Icon, IconButton, OptionList, Popover, Select, Skeleton, useToast, useUnsavedChanges, type Option } from "@kit";

import { api, errorText } from "../api";
import * as d from "../dec";
import { day, money, pct, plural } from "../fmt";
import { Amount } from "../parts/Amount";
import { CategoryButton } from "../parts/pickers";
import { LoadView } from "../parts/ui";
import { href } from "../routes";
import { useFin, useLoad, useWrite } from "../store";
import type { Chain, ChainDetail, ChainLink, Evidence, Txn } from "../types";

/** EXPLORERS: the transaction page of each network. */
export const EXPLORERS: Record<string, string> = {
  ethereum: "https://etherscan.io/tx/",
  eth: "https://etherscan.io/tx/",
  tron: "https://tronscan.org/#/transaction/",
  trc20: "https://tronscan.org/#/transaction/",
  bitcoin: "https://mempool.space/tx/",
  btc: "https://mempool.space/tx/",
  polygon: "https://polygonscan.com/tx/",
  bsc: "https://bscscan.com/tx/",
  solana: "https://solscan.io/tx/",
  arbitrum: "https://arbiscan.io/tx/",
  base: "https://basescan.org/tx/",
  optimism: "https://optimistic.etherscan.io/tx/",
  ton: "https://tonviewer.com/transaction/",
  avalanche: "https://snowtrace.io/tx/",
};

/** explorerURL: the page of a transaction hash on its network, or "". */
export function explorerURL(network: string | undefined, hash: string | undefined): string {
  if (!hash) return "";
  const base = EXPLORERS[(network ?? "").toLowerCase()];
  return base ? `${base}${encodeURIComponent(hash)}` : "";
}

const EVIDENCE_LABEL: Record<string, string> = { tx_hash: "Transaction hash", statement: "Intermediary's statement", receipt: "Receipt", note: "Note" };

export function Chains() {
  const { route } = useFin();
  const open = route.query.chain;
  return open ? <ChainEditor id={open} /> : <ChainList />;
}

function ChainList() {
  const { tick, look, navigate, entity } = useFin();
  const load = useLoad(() => api.chains(), [tick]);
  return (
    <LoadView load={load}>
      {(chains) =>
        chains.length === 0 ? (
          <EmptyState icon="branch" text="No chains yet. Open a payment to an intermediary and follow it to its recipients." primary={{ label: "Show the lines", run: () => navigate(href("/txns", { entity: entity || undefined })) }} />
        ) : (
          <table className="fin-table fin-table-list">
            <thead>
              <tr>
                <th scope="col">Chain</th>
                <th scope="col">Intermediary</th>
                <th scope="col" className="fin-num">
                  Recipients
                </th>
                <th scope="col" className="fin-num">
                  Delivered, USD
                </th>
              </tr>
            </thead>
            <tbody>
              {chains.map((c) => (
                <tr key={c.id} className="fin-row-drill" tabIndex={0} onClick={() => navigate(href("/txns", { view: "chains", chain: c.id, entity: entity || undefined }))} onKeyDown={(e) => e.key === "Enter" && navigate(href("/txns", { view: "chains", chain: c.id, entity: entity || undefined }))}>
                  <th scope="row">{c.name}</th>
                  <td>{look.counterparty.get(c.intermediary ?? "")?.name ?? "—"}</td>
                  <td className="fin-num ui-tnum">{c.links.length}</td>
                  <td className="fin-num">
                    <Amount value={d.sum(c.links.map((l) => l.usd_amount))} currency="USD" />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )
      }
    </LoadView>
  );
}

function ChainEditor({ id }: { id: string }) {
  const { tick } = useFin();
  const load = useLoad(() => api.chain(id), [id, tick]);
  if (load.error) return <ErrorState text={errorText(load.error)} onRetry={() => void load.reload()} />;
  if (!load.data) return <Skeleton shape="text" count={8} />;
  return <ChainForm key={load.data.chain.version ?? id} detail={load.data} reload={() => void load.reload()} />;
}

function emptyLink(today: string): ChainLink {
  return { person: "", amount: "", currency: "USDT", usd_amount: "", date: today, purpose: "", evidence: [] };
}

function ChainForm({ detail, reload }: { detail: ChainDetail; reload: () => void }) {
  const { meta, look, canWrite, navigate, entity, today, reloadMeta } = useFin();
  const write = useWrite();
  const { toast } = useToast();
  const [c, setC] = useState<Chain>(detail.chain);
  const [sources, setSources] = useState<Txn[]>(detail.txns.filter((t) => detail.chain.source.includes(t.id)));
  const dirty = JSON.stringify(c) !== JSON.stringify(detail.chain);
  useUnsavedChanges(dirty, { label: `the chain ${c.name}`, save: () => save().then(() => true), discard: () => setC(detail.chain) });

  const persons = meta.dims.find((x) => x.id === "person");
  const teams = meta.dims.find((x) => x.id === "team");
  // a value already on the chain stays visible even when the dimension
  // does not list it (yet), so saving never drops it
  const withStored = (opts: Option[], stored: (string | undefined)[]): Option[] => {
    const have = new Set(opts.map((o) => o.value));
    const extra = [...new Set(stored.filter((v): v is string => !!v && !have.has(v)))].map((v) => ({ value: v, label: v }));
    return [...opts, ...extra];
  };
  const personOpts = withStored((persons?.values ?? []).filter((v) => !v.archived).map((v) => ({ value: v.id, label: v.name })), c.links.map((l) => l.person));
  const teamOpts = withStored((teams?.values ?? []).filter((v) => !v.archived).map((v) => ({ value: v.id, label: v.name })), c.links.map((l) => l.team));
  const cpOpts: Option[] = meta.counterparties.map((x) => ({ value: x.id, label: x.name }));

  const setLink = (i: number, p: Partial<ChainLink>) => setC((cc) => ({ ...cc, links: cc.links.map((l, k) => (k === i ? { ...l, ...p } : l)) }));
  const setEv = (i: number, j: number, p: Partial<Evidence>) => setLink(i, { evidence: (c.links[i].evidence ?? []).map((e, k) => (k === j ? { ...e, ...p } : e)) });

  const save = async () => {
    const bad = c.links.findIndex((l) => !l.person || !d.parseTyped(l.amount || "") || !l.currency);
    if (bad >= 0) {
      toast({ text: `Recipient ${bad + 1} needs a person, an amount and a currency.`, tone: "error" });
      throw new Error("incomplete");
    }
    const body: Chain = { ...c, source: sources.map((s) => s.id), links: c.links.map((l) => ({ ...l, amount: d.abs(d.parseTyped(l.amount) ?? "0"), usd_amount: d.parseTyped(l.usd_amount || "0") ?? "0" })) };
    await write({
      label: "Chain saved",
      call: () => api.saveChain(body, false),
      onDone: reload,
      onUndone: reload,
      reapply: async (cur) => {
        await api.saveChain({ ...body, version: (cur as Chain).version }, false);
        reload();
      },
    });
  };

  const sum = detail.summary;
  const back = () => navigate(href("/txns", { view: "chains", entity: entity || undefined }));
  const createPerson = canWrite
    ? async (name: string, i: number, kind: "person" | "team") => {
        try {
          const r = await api.addDimValue(kind, { id: "", name });
          await reloadMeta();
          setLink(i, kind === "person" ? { person: r.value.id } : { team: r.value.id });
        } catch (e) {
          toast({ text: `The value was not added. ${errorText(e)}`, tone: "error" });
        }
      }
    : undefined;

  return (
    <div className="fin-chain">
      <div className="fin-toolbar">
        <button type="button" className="ui-link-btn" onClick={back}>
          <Icon name="chevron-left" size={12} /> All chains
        </button>
        <span className="ui-toolbar-gap" />
        {canWrite && (
          <>
            <button
              type="button"
              className="ui-btn ui-btn-small ui-btn-ghost"
              onClick={() =>
                void write({
                  label: "Chain deleted",
                  call: () => api.deleteChain(c.id),
                  onDone: back,
                })
              }
            >
              <Icon name="trash" size={14} /> Delete
            </button>
            <button type="button" className="ui-btn ui-btn-small ui-btn-primary" disabled={!dirty} onClick={() => void save().catch(() => undefined)}>
              Save the chain
            </button>
          </>
        )}
      </div>
      <div className="fin-form-grid">
        <label className="fin-label">
          Name
          <input className="ui-input" value={c.name} disabled={!canWrite} onChange={(e) => setC({ ...c, name: e.target.value })} />
        </label>
        <div className="fin-label">
          Intermediary
          <Select options={cpOpts} value={c.intermediary || null} onChange={(v) => setC({ ...c, intermediary: v ?? "" })} label="Intermediary" placeholder="Who passed the money on" clearable disabled={!canWrite} />
        </div>
      </div>

      <section className="fin-psec">
        <h3 className="fin-psec-title">Source payments</h3>
        <ul className="fin-list">
          {sources.map((t) => (
            <li key={t.id}>
              <a
                className="ui-link"
                href={href(`/txns/${encodeURIComponent(t.id)}`, { entity: entity || undefined })}
                onClick={(e) => {
                  e.preventDefault();
                  navigate(href(`/txns/${encodeURIComponent(t.id)}`, { entity: entity || undefined }));
                }}
              >
                {day(t.date)} · {t.counterparty || t.description}
              </a>
              <Amount value={t.amount} currency={t.currency} />
              <Amount value={t.usd_amount} currency="USD" className="fin-amount-sub" />
              {canWrite && sources.length > 1 && <IconButton icon="x" label="Remove this payment from the chain" onClick={() => setSources((s) => s.filter((x) => x.id !== t.id))} />}
            </li>
          ))}
        </ul>
        {canWrite && <AddSource onAdd={(t) => setSources((s) => (s.some((x) => x.id === t.id) ? s : [...s, t]))} />}
      </section>

      <section className="fin-psec">
        <h3 className="fin-psec-title">Recipients</h3>
        {c.links.length === 0 && <p className="ui-faint">No recipients yet.</p>}
        <div className="fin-links">
          {c.links.map((l, i) => (
            <div key={i} className="fin-link-card">
              <div className="fin-form-grid">
                <div className="fin-label">
                  Person
                  <Select options={personOpts} value={l.person || null} onChange={(v) => setLink(i, { person: v ?? "" })} label={`Recipient ${i + 1}`} placeholder="Who received it" disabled={!canWrite} onCreate={createPerson ? (n) => void createPerson(n, i, "person") : undefined} />
                </div>
                <div className="fin-label">
                  Team
                  <Select options={teamOpts} value={l.team || null} onChange={(v) => setLink(i, { team: v ?? "" })} label={`Team of recipient ${i + 1}`} placeholder="Team" clearable disabled={!canWrite} onCreate={createPerson ? (n) => void createPerson(n, i, "team") : undefined} />
                </div>
                <label className="fin-label">
                  Amount
                  <input className="ui-input" inputMode="decimal" value={l.amount} disabled={!canWrite} onChange={(e) => setLink(i, { amount: e.target.value })} />
                </label>
                <label className="fin-label">
                  Currency or token
                  <input className="ui-input" value={l.currency} disabled={!canWrite} onChange={(e) => setLink(i, { currency: e.target.value.toUpperCase() })} />
                </label>
                <label className="fin-label">
                  Value in USD at payment
                  <input className="ui-input" inputMode="decimal" value={l.usd_amount} disabled={!canWrite} onChange={(e) => setLink(i, { usd_amount: e.target.value })} />
                </label>
                <label className="fin-label">
                  Date
                  <input className="ui-input" type="date" value={l.date} disabled={!canWrite} onChange={(e) => setLink(i, { date: e.target.value })} />
                </label>
                <label className="fin-label fin-field-wide">
                  Purpose
                  <input className="ui-input" value={l.purpose ?? ""} disabled={!canWrite} placeholder="Salary for March" onChange={(e) => setLink(i, { purpose: e.target.value })} />
                </label>
                <div className="fin-label">
                  Category
                  <CategoryButton value={l.category ?? ""} onChange={(v) => setLink(i, { category: v })} disabled={!canWrite} />
                </div>
              </div>
              <div className="fin-evidence">
                <span className="fin-label">Evidence</span>
                {(l.evidence ?? []).map((ev, j) => {
                  const url = ev.kind === "tx_hash" ? explorerURL(ev.network, ev.value) : "";
                  return (
                    <div key={j} className="fin-ev-row">
                      <select className="ui-input ui-input-small" aria-label="Kind of evidence" value={ev.kind} disabled={!canWrite} onChange={(e) => setEv(i, j, { kind: e.target.value })}>
                        {Object.entries(EVIDENCE_LABEL).map(([k, v]) => (
                          <option key={k} value={k}>
                            {v}
                          </option>
                        ))}
                      </select>
                      {ev.kind === "tx_hash" && (
                        <select className="ui-input ui-input-small" aria-label="Network" value={ev.network ?? ""} disabled={!canWrite} onChange={(e) => setEv(i, j, { network: e.target.value })}>
                          <option value="">Network</option>
                          {["tron", "ethereum", "bitcoin", "polygon", "bsc", "solana", "arbitrum", "base", "optimism", "ton", "avalanche"].map((n) => (
                            <option key={n} value={n}>
                              {n[0].toUpperCase() + n.slice(1)}
                            </option>
                          ))}
                        </select>
                      )}
                      {ev.kind !== "statement" && ev.kind !== "receipt" ? (
                        <input className="ui-input ui-input-small fin-ev-value" aria-label="Hash or note" value={ev.value ?? ""} disabled={!canWrite} onChange={(e) => setEv(i, j, { value: e.target.value })} />
                      ) : ev.doc ? (
                        <a className="ui-link" href={api.documentURL(ev.doc)} target="_blank" rel="noreferrer">
                          <Icon name="file" size={14} /> Open the document
                        </a>
                      ) : canWrite ? (
                        <label className="ui-btn ui-btn-small">
                          Attach the file
                          <input
                            type="file"
                            hidden
                            onChange={async (e) => {
                              const f = e.target.files?.[0];
                              if (!f) return;
                              try {
                                const r = await api.uploadDocument(f, "evidence", { entity: sources[0]?.entity });
                                setEv(i, j, { doc: r.document.id, value: f.name });
                              } catch (err) {
                                toast({ text: `The file was not attached. ${errorText(err)}`, tone: "error" });
                              }
                            }}
                          />
                        </label>
                      ) : null}
                      {url && (
                        <a className="ui-link" href={url} target="_blank" rel="noreferrer">
                          <Icon name="external" size={12} /> Explorer
                        </a>
                      )}
                      {canWrite && <IconButton icon="x" label="Remove this evidence" onClick={() => setLink(i, { evidence: (l.evidence ?? []).filter((_, k) => k !== j) })} />}
                    </div>
                  );
                })}
                {canWrite && (
                  <button type="button" className="ui-link-btn" onClick={() => setLink(i, { evidence: [...(l.evidence ?? []), { kind: "tx_hash", network: "tron", value: "" }] })}>
                    <Icon name="plus" size={12} /> Add evidence
                  </button>
                )}
              </div>
              {canWrite && (
                <button type="button" className="ui-link-btn fin-danger-link" onClick={() => setC({ ...c, links: c.links.filter((_, k) => k !== i) })}>
                  Remove recipient {i + 1}
                </button>
              )}
            </div>
          ))}
        </div>
        {canWrite && (
          <button type="button" className="ui-btn ui-btn-small" onClick={() => setC({ ...c, links: [...c.links, emptyLink(today)] })}>
            <Icon name="plus" size={14} /> Add a recipient
          </button>
        )}
      </section>

      <section className="fin-psec">
        <h3 className="fin-psec-title">Summary</h3>
        <dl className="fin-dl">
          <div className="fin-dl-row">
            <dt>Paid by the company</dt>
            <dd>
              <Amount value={sum.source_usd} currency="USD" />
            </dd>
          </div>
          <div className="fin-dl-row">
            <dt>Delivered to {plural(c.links.length, "recipient")}</dt>
            <dd>
              <Amount value={sum.delivered_usd} currency="USD" />
            </dd>
          </div>
          <div className="fin-dl-row">
            <dt>Kept by {look.counterparty.get(c.intermediary ?? "")?.name ?? "the intermediary"}</dt>
            <dd>
              <Amount value={sum.kept_usd} currency="USD" /> {!d.isZero(sum.source_usd) && <span className="ui-faint">({pct(d.div(sum.kept_usd, sum.source_usd))})</span>}
            </dd>
          </div>
        </dl>
        {dirty && <p className="ui-faint">The summary updates after you save.</p>}
      </section>
      <label className="fin-label">
        Note
        <textarea className="ui-input" rows={2} value={c.note ?? ""} disabled={!canWrite} onChange={(e) => setC({ ...c, note: e.target.value })} />
      </label>
    </div>
  );
}

/** AddSource: find a payment to add to the chain. */
function AddSource({ onAdd }: { onAdd: (t: Txn) => void }) {
  const ref = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false);
  const [found, setFound] = useState<Txn[]>([]);
  const [q, setQ] = useState("");
  useEffect(() => {
    if (q.trim().length < 2) {
      setFound([]);
      return;
    }
    const ctl = new AbortController();
    const t = window.setTimeout(() => void api.search(q.trim(), ctl.signal).then((r) => setFound(r.txns)).catch(() => undefined), 150);
    return () => {
      ctl.abort();
      window.clearTimeout(t);
    };
  }, [q]);
  return (
    <>
      <button ref={ref} type="button" className="ui-btn ui-btn-small" onClick={() => setOpen(true)}>
        <Icon name="plus" size={14} /> Add a payment
      </button>
      <Popover open={open} onClose={() => setOpen(false)} anchor={ref} label="Add a payment" width={380}>
        <div className="fin-pop-form">
          <input className="ui-input" autoFocus placeholder="Find a payment…" aria-label="Find a payment" value={q} onChange={(e) => setQ(e.target.value)} />
          <OptionList
            options={found.map((t) => ({ value: t.id, label: `${day(t.date)} · ${t.counterparty || t.description || t.id}`, hint: money(t.amount, t.currency) }))}
            selected={[]}
            onPick={(id) => {
              const t = found.find((x) => x.id === id);
              if (t) onAdd(t);
              setOpen(false);
            }}
            onClose={() => setOpen(false)}
            label="Payments found"
          />
        </div>
      </Popover>
    </>
  );
}
