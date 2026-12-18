// Accountant maps, exchange rates and crypto holdings.

import { useMemo, useState } from "react";

import { Badge, EmptyState, Segmented } from "@kit";

import { api } from "../../api";
import * as d from "../../dec";
import { day, plural } from "../../fmt";
import { Amount } from "../../parts/Amount";
import { addMonth, LoadView } from "../../parts/ui";
import { flattenTree } from "../../cats";
import { useFin, useLoad, useWrite } from "../../store";
import type { AccountMap, LedgerAccount, Rate } from "../../types";
import { SectionHead } from "./common";
import { RATE_SOURCES } from "./Records";

// ---------------- accountant maps ----------------

/** parseChart: "code name" per line into ledger accounts. */
export function parseChart(text: string): LedgerAccount[] {
  return text
    .split("\n")
    .map((l) => l.trim())
    .filter(Boolean)
    .map((l) => {
      const m = /^(\S+)[\s;,\t]+(.*)$/.exec(l);
      return m ? { code: m[1], name: m[2].trim() } : { code: l, name: "" };
    });
}

export function Maps() {
  const { meta, route, navigate } = useFin();
  const ents = meta.entities.filter((e) => !e.archived);
  const ent = route.query.entity && ents.some((e) => e.id === route.query.entity) ? route.query.entity : ents[0]?.id;
  if (!ent) return <EmptyState icon="company" text="Add an entity first; each has its own map to the accountant's chart." />;
  const e = ents.find((x) => x.id === ent);
  const map = meta.account_maps?.find((m) => m.entity === ent) ?? { entity: ent, chart: e?.chart ?? "", accounts: [], map: {}, bank: {} };
  return (
    <>
      <SectionHead title="Accountant maps">
        {ents.length > 1 && <Segmented<string> label="Entity" value={ent} onChange={(v) => navigate(`/setup/maps?entity=${encodeURIComponent(v)}`, { replace: true })} items={ents.map((x) => ({ id: x.id, label: x.name }))} />}
      </SectionHead>
      <MapEditor key={ent + (map.version ?? "")} initial={map} />
    </>
  );
}

function MapEditor({ initial }: { initial: AccountMap }) {
  const { meta, canAdmin, reloadMeta, look } = useFin();
  const write = useWrite();
  const [m, setM] = useState<AccountMap>(initial);
  const [chart, setChart] = useState(initial.accounts.map((a) => `${a.code} ${a.name}`).join("\n"));
  const codes = useMemo(() => parseChart(chart), [chart]);
  const cats = flattenTree(meta.categories).filter((n) => n.leaf && !n.cat.archived);
  const accounts = meta.accounts.filter((a) => a.entity === m.entity && !a.archived);
  const unmapped = cats.filter((n) => !m.map[n.cat.id]).length;
  const dirty = JSON.stringify({ ...m, accounts: codes }) !== JSON.stringify(initial);
  const save = () =>
    void write({
      label: `Map of ${look.entityName(m.entity)} saved`,
      call: () => api.saveAccountMap({ ...m, accounts: codes }),
      onDone: () => void reloadMeta(),
      onUndone: () => void reloadMeta(),
    });
  const codeSelect = (value: string, onChange: (v: string) => void, label: string) => (
    <select className="ui-input ui-input-small" aria-label={label} value={value} disabled={!canAdmin} onChange={(e) => onChange(e.target.value)}>
      <option value="">—</option>
      {codes.map((c) => (
        <option key={c.code} value={c.code}>
          {c.code} {c.name}
        </option>
      ))}
    </select>
  );
  return (
    <div className="fin-map">
      <div className="fin-toolbar">
        <span>{unmapped ? <Badge tone="warning">{plural(unmapped, "category")} without an account</Badge> : <Badge tone="success">Every category is mapped</Badge>}</span>
        <span className="ui-toolbar-gap" />
        {canAdmin && (
          <button type="button" className="ui-btn ui-btn-small ui-btn-primary" disabled={!dirty} onClick={save}>
            Save the map
          </button>
        )}
      </div>
      <div className="fin-split-view">
        <div className="fin-split-side">
          <label className="fin-label">
            Accountant's chart: a code and a name per line
            <textarea className="ui-input fin-mono" rows={18} value={chart} disabled={!canAdmin} placeholder={"518100 Services\n521100 Wages\n602100 Revenue from services"} onChange={(e) => setChart(e.target.value)} />
          </label>
        </div>
        <div className="fin-split-main">
          <table className="fin-table fin-table-list">
            <thead>
              <tr>
                <th scope="col">Category</th>
                <th scope="col">Accountant's account</th>
              </tr>
            </thead>
            <tbody>
              {cats.map((n) => (
                <tr key={n.cat.id}>
                  <th scope="row">{look.catLabel(n.cat.id)}</th>
                  <td>{codeSelect(m.map[n.cat.id] ?? "", (v) => setM({ ...m, map: { ...m.map, [n.cat.id]: v } }), `Account for ${n.cat.name}`)}</td>
                </tr>
              ))}
            </tbody>
          </table>
          {accounts.length > 0 && (
            <table className="fin-table fin-table-list">
              <thead>
                <tr>
                  <th scope="col">Money account</th>
                  <th scope="col">Accountant's account</th>
                </tr>
              </thead>
              <tbody>
                {accounts.map((a) => (
                  <tr key={a.id}>
                    <th scope="row">{a.name}</th>
                    <td>{codeSelect(m.bank?.[a.id] ?? "", (v) => setM({ ...m, bank: { ...(m.bank ?? {}), [a.id]: v } }), `Account for ${a.name}`)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      </div>
    </div>
  );
}

// ---------------- rates ----------------

export function Rates() {
  const { canAdmin, today, meta, route, navigate, tick } = useFin();
  const write = useWrite();
  const q = route.query;
  const from = q.from || `${addMonth(today.slice(0, 7), -1)}-01`;
  const to = q.to || today;
  const base = q.base ?? "";
  const quote = q.quote ?? "";
  const set = (p: Record<string, string>) => navigate(`/setup/rates?${new URLSearchParams({ ...q, ...p }).toString()}`, { replace: true });
  const load = useLoad(() => api.rates({ base: base || undefined, quote: quote || undefined, from, to }), [base, quote, from, to, tick]);
  const [r, setR] = useState<Rate>({ date: today, base: "USD", quote: "CZK", rate: "", source: "manual" });
  const [fetchSrc, setFetchSrc] = useState(meta.entities[0]?.rate_source || "cnb");
  const currencies = [...new Set(["USD", "EUR", "CZK", ...meta.accounts.map((a) => a.currency), ...meta.entities.map((e) => e.currency)])].filter((c) => d.isFiat(c));
  return (
    <>
      <SectionHead title="Exchange rates" />
      <div className="fin-filters" role="group" aria-label="Rates shown">
        <select className="ui-input ui-input-small" aria-label="Base currency" value={base} onChange={(e) => set({ base: e.target.value })}>
          <option value="">Any base</option>
          {currencies.map((c) => (
            <option key={c}>{c}</option>
          ))}
        </select>
        <select className="ui-input ui-input-small" aria-label="Quote currency" value={quote} onChange={(e) => set({ quote: e.target.value })}>
          <option value="">Any quote</option>
          {currencies.map((c) => (
            <option key={c}>{c}</option>
          ))}
        </select>
        <span className="fin-range">
          <input type="date" className="ui-input ui-input-small" aria-label="From" value={from} onChange={(e) => set({ from: e.target.value })} />
          <span aria-hidden="true">–</span>
          <input type="date" className="ui-input ui-input-small" aria-label="To" value={to} onChange={(e) => set({ to: e.target.value })} />
        </span>
        <span className="ui-toolbar-gap" />
        {canAdmin && (
          <span className="fin-inline-form">
            <select className="ui-input ui-input-small" aria-label="Fetch rates from" value={fetchSrc} onChange={(e) => setFetchSrc(e.target.value)}>
              {RATE_SOURCES.map((s) => (
                <option key={s.value} value={s.value}>
                  {s.label}
                </option>
              ))}
            </select>
            <button type="button" className="ui-btn ui-btn-small" onClick={() => void write({ label: "Rates fetched", call: () => api.fetchRates(fetchSrc, from, to), onDone: () => void load.reload(), onUndone: () => void load.reload() })}>
              Fetch for this period
            </button>
          </span>
        )}
      </div>
      {canAdmin && (
        <form
          className="fin-inline-form fin-pad"
          onSubmit={(e) => {
            e.preventDefault();
            const rate = d.parseTyped(r.rate);
            if (!rate) return;
            void write({ label: `Rate ${r.base}/${r.quote} on ${day(r.date)} added`, call: () => api.addRate({ ...r, rate }), onDone: () => void load.reload(), onUndone: () => void load.reload() });
          }}
        >
          <input type="date" className="ui-input ui-input-small" aria-label="Date" value={r.date} onChange={(e) => setR({ ...r, date: e.target.value })} />
          <input className="ui-input ui-input-small fin-code" aria-label="Base" value={r.base} onChange={(e) => setR({ ...r, base: e.target.value.toUpperCase() })} />
          <input className="ui-input ui-input-small fin-code" aria-label="Quote" value={r.quote} onChange={(e) => setR({ ...r, quote: e.target.value.toUpperCase() })} />
          <input className="ui-input ui-input-small ui-tnum fin-amt-input" aria-label="Rate" inputMode="decimal" placeholder="Rate" value={r.rate} onChange={(e) => setR({ ...r, rate: e.target.value })} />
          <button type="submit" className="ui-btn ui-btn-small" disabled={!d.parseTyped(r.rate)}>
            Add a rate
          </button>
        </form>
      )}
      <LoadView load={load}>
        {(rates) =>
          rates.length === 0 ? (
            <EmptyState icon="globe" text="No rates for this period. Fetch them from the central bank, or add one." />
          ) : (
            <table className="fin-table fin-table-list">
              <thead>
                <tr>
                  <th scope="col">Date</th>
                  <th scope="col">Pair</th>
                  <th scope="col" className="fin-num">
                    Rate
                  </th>
                  <th scope="col">Source</th>
                </tr>
              </thead>
              <tbody>
                {rates.map((x, i) => (
                  <tr key={i}>
                    <th scope="row">{day(x.date)}</th>
                    <td>
                      {x.base}/{x.quote}
                    </td>
                    <td className="fin-num ui-tnum">{x.rate}</td>
                    <td>{RATE_SOURCES.find((s) => s.value === x.source)?.label ?? x.source}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )
        }
      </LoadView>
    </>
  );
}

// ---------------- crypto ----------------

export function Crypto() {
  const { meta, route, navigate } = useFin();
  const wallets = meta.accounts.filter((a) => a.holdings);
  const acc = route.query.account && wallets.some((a) => a.id === route.query.account) ? route.query.account : wallets[0]?.id;
  if (!acc) return <EmptyState icon="money" text="No account holds tokens as an asset. To follow the lots and valuations of a wallet, mark it in Accounts as holding tokens." primary={{ label: "Open accounts", run: () => navigate("/setup/accounts") }} />;
  return (
    <>
      <SectionHead title="Crypto holdings">
        {wallets.length > 1 && <Segmented<string> label="Account" value={acc} onChange={(v) => navigate(`/setup/crypto?account=${encodeURIComponent(v)}`, { replace: true })} items={wallets.map((x) => ({ id: x.id, label: x.name }))} />}
      </SectionHead>
      <Holdings key={acc} account={acc} />
    </>
  );
}

function Holdings({ account }: { account: string }) {
  const { tick, canAdmin, today, meta } = useFin();
  const write = useWrite();
  const lots = useLoad(() => api.lots(account), [account, tick]);
  const vals = useLoad(() => api.valuations(account), [account, tick]);
  const acc = meta.accounts.find((a) => a.id === account);
  const [v, setV] = useState({ token: acc?.currency ?? "", date: today, price_usd: "" });
  return (
    <>
      <section className="fin-psec">
        <h3 className="ui-h3">Lots</h3>
        <LoadView load={lots}>
          {(list) =>
            list.length === 0 ? (
              <p className="ui-faint">No lots: tokens arrive into lots when the account's lines are confirmed.</p>
            ) : (
              <table className="fin-table fin-table-list">
                <thead>
                  <tr>
                    <th scope="col">Acquired</th>
                    <th scope="col">Token</th>
                    <th scope="col" className="fin-num">
                      Quantity
                    </th>
                    <th scope="col" className="fin-num">
                      Cost, USD
                    </th>
                    <th scope="col" className="fin-num">
                      Remaining
                    </th>
                    <th scope="col" className="fin-num">
                      Realised gain, USD
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {list.map((l) => (
                    <tr key={l.id}>
                      <th scope="row">{day(l.acquired)}</th>
                      <td>{l.token}</td>
                      <td className="fin-num ui-tnum">{l.qty}</td>
                      <td className="fin-num">
                        <Amount value={l.cost_usd} currency="USD" />
                      </td>
                      <td className="fin-num ui-tnum">{l.remaining}</td>
                      <td className="fin-num">
                        <Amount value={d.sum((l.disposals ?? []).map((x) => x.gain_usd))} currency="USD" />
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )
          }
        </LoadView>
      </section>
      <section className="fin-psec">
        <h3 className="ui-h3">Valuations</h3>
        {canAdmin && (
          <form
            className="fin-inline-form"
            onSubmit={(e) => {
              e.preventDefault();
              const price = d.parseTyped(v.price_usd);
              if (!price) return;
              void write({ label: `${v.token} valued on ${day(v.date)}`, call: () => api.addValuation({ account, token: v.token, date: v.date, price_usd: price }), onDone: () => void vals.reload(), onUndone: () => void vals.reload() });
            }}
          >
            <input className="ui-input ui-input-small fin-code" aria-label="Token" value={v.token} onChange={(e) => setV({ ...v, token: e.target.value.toUpperCase() })} />
            <input type="date" className="ui-input ui-input-small" aria-label="Date" value={v.date} onChange={(e) => setV({ ...v, date: e.target.value })} />
            <input className="ui-input ui-input-small ui-tnum fin-amt-input" inputMode="decimal" aria-label="Price in USD" placeholder="Price, USD" value={v.price_usd} onChange={(e) => setV({ ...v, price_usd: e.target.value })} />
            <button type="submit" className="ui-btn ui-btn-small" disabled={!d.parseTyped(v.price_usd)}>
              Value
            </button>
          </form>
        )}
        <LoadView load={vals}>
          {(list) =>
            list.length === 0 ? (
              <p className="ui-faint">No valuations yet.</p>
            ) : (
              <table className="fin-table fin-table-list">
                <thead>
                  <tr>
                    <th scope="col">Date</th>
                    <th scope="col">Token</th>
                    <th scope="col" className="fin-num">
                      Quantity
                    </th>
                    <th scope="col" className="fin-num">
                      Price, USD
                    </th>
                    <th scope="col" className="fin-num">
                      Fair value
                    </th>
                    <th scope="col" className="fin-num">
                      Carrying value
                    </th>
                    <th scope="col" className="fin-num">
                      Gain
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {list.map((x) => (
                    <tr key={x.id}>
                      <th scope="row">{day(x.date)}</th>
                      <td>{x.token}</td>
                      <td className="fin-num ui-tnum">{x.qty}</td>
                      <td className="fin-num ui-tnum">{x.price_usd}</td>
                      <td className="fin-num">
                        <Amount value={x.fair_usd} currency="USD" />
                      </td>
                      <td className="fin-num">
                        <Amount value={x.carrying_usd} currency="USD" />
                      </td>
                      <td className="fin-num">
                        <Amount value={x.gain_usd} currency="USD" plus />
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )
          }
        </LoadView>
      </section>
    </>
  );
}
