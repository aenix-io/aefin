// Setup sections that are lists of records with a form: entities,
// accounts, counterparties (with merge), contracts (with the CRM's won
// deals) and recurring payments (with detection from the history).

import { useMemo, useState } from "react";

import { Badge, Modal, Select, useToast, type Option } from "@kit";

import { api, errorText } from "../../api";
import * as d from "../../dec";
import { day, money, plural } from "../../fmt";
import { Amount } from "../../parts/Amount";
import { DimChips, DimPopover } from "../../parts/pickers";
import { LoadView } from "../../parts/ui";
import { useFin, useLoad, useWrite } from "../../store";
import type { Account, Contract, Counterparty, CrmDeal, Entity, Recurring } from "../../types";
import { AddButton, RecordDialog, RecordTable, SectionHead, slug, type FormField } from "./common";
import { CrmPicker } from "./CrmPicker";
import { crmBase, wonDeals } from "./crm";

const opt = (pairs: [string, string][]): Option[] => pairs.map(([value, label]) => ({ value, label }));

export const ENTITY_KINDS = opt([
  ["corp", "Corporation"],
  ["sro", "Limited company (s.r.o.)"],
  ["sole", "Sole proprietorship"],
]);
export const RATE_SOURCES = opt([
  ["cnb", "Czech National Bank"],
  ["ecb", "European Central Bank"],
  ["fed", "Federal Reserve"],
]);
export const CHARTS = opt([
  ["us-gaap", "US GAAP"],
  ["cz", "Czech chart of accounts"],
  ["none", "None"],
]);
export const ACCOUNT_KINDS = opt([
  ["bank", "Bank account"],
  ["card", "Card"],
  ["processor", "Payment processor"],
  ["wallet", "Crypto wallet"],
  ["exchange", "Crypto exchange"],
  ["cash", "Cash"],
]);

// ---------------- entities ----------------

const ENTITY_FIELDS: FormField<Entity>[] = [
  { key: "name", label: "Name", required: true, placeholder: "Northwind s.r.o." },
  { key: "id", label: "Short id", fixed: true, required: true, hint: "Used in links and files; it does not change later." },
  { key: "kind", label: "Kind", kind: "select", options: ENTITY_KINDS, required: true },
  { key: "country", label: "Country", placeholder: "CZ", required: true },
  { key: "currency", label: "Currency of the books", placeholder: "CZK", required: true },
  { key: "rate_source", label: "Exchange rates from", kind: "select", options: RATE_SOURCES, required: true },
  { key: "chart", label: "Chart of accounts", kind: "select", options: CHARTS },
  { key: "reg_id", label: "Registration number" },
  { key: "vat_id", label: "VAT number" },
  { key: "vat_payer", label: "Pays VAT", kind: "bool" },
  { key: "doc_threshold", label: "Document needed above", kind: "money", hint: "A payment above this amount needs a receipt or an invoice at the close." },
  { key: "history_from", label: "History starts", kind: "month" },
  { key: "archived", label: "Archived", kind: "bool" },
];

function newEntity(): Entity {
  return { id: "", name: "", kind: "sro", country: "", currency: "", rate_source: "cnb", chart: "", vat_payer: false, reg_id: "", vat_id: "", doc_threshold: "0", history_from: "", archived: false };
}

export function Entities() {
  const { meta, canAdmin, reloadMeta } = useFin();
  const [open, setOpen] = useState<{ v: Entity; isNew: boolean } | null>(null);
  return (
    <>
      <SectionHead title="Entities">{canAdmin && <AddButton label="Add an entity" onClick={() => setOpen({ v: newEntity(), isNew: true })} />}</SectionHead>
      <RecordTable
        items={meta.entities}
        rowKey={(e) => e.id}
        dim={(e) => e.archived}
        onOpen={(e) => setOpen({ v: e, isNew: false })}
        empty="No entities yet. Add the companies whose money aefin keeps."
        emptyIcon="company"
        columns={[
          { label: "Name", render: (e) => e.name },
          { label: "Kind", render: (e) => ENTITY_KINDS.find((k) => k.value === e.kind)?.label ?? e.kind },
          { label: "Country", render: (e) => e.country },
          { label: "Currency", render: (e) => e.currency },
          { label: "Rates", render: (e) => RATE_SOURCES.find((k) => k.value === e.rate_source)?.label ?? e.rate_source },
          { label: "", render: (e) => (e.archived ? <Badge tone="neutral">Archived</Badge> : e.vat_payer ? <Badge tone="neutral">VAT payer</Badge> : null) },
        ]}
      />
      {open && (
        <RecordDialog
          title={open.isNew ? "Add an entity" : open.v.name}
          value={open.v}
          fields={ENTITY_FIELDS.map((f) => (f.key === "id" && open.isNew ? { ...f, placeholder: "northwind-sro" } : f))}
          isNew={open.isNew}
          disabled={!canAdmin}
          onClose={() => setOpen(null)}
          label={(e) => (open.isNew ? `${e.name} added` : `${e.name} saved`)}
          save={(e) => api.saveEntity({ ...e, id: e.id || slug(e.name), currency: e.currency.toUpperCase(), country: e.country.toUpperCase() }, open.isNew)}
          onSaved={() => void reloadMeta()}
        />
      )}
    </>
  );
}

// ---------------- accounts ----------------

function accountFields(entities: Entity[]): FormField<Account>[] {
  const crypto = (a: Account) => a.kind === "wallet" || a.kind === "exchange";
  const bank = (a: Account) => a.kind === "bank" || a.kind === "card" || a.kind === "processor";
  return [
    { key: "name", label: "Name", required: true, placeholder: "Example Bank EUR" },
    { key: "entity", label: "Entity", kind: "select", options: entities.map((e) => ({ value: e.id, label: e.name })), required: true, fixed: true },
    { key: "kind", label: "Kind", kind: "select", options: ACCOUNT_KINDS, required: true },
    { key: "currency", label: "Currency or token", required: true, placeholder: "EUR" },
    { key: "bank", label: "Bank", when: bank },
    { key: "iban", label: "IBAN", when: bank, placeholder: "CZ65 0800 0000 1920 0014 5399" },
    { key: "number", label: "Account number", when: bank },
    { key: "bic", label: "BIC", when: bank },
    { key: "network", label: "Network", when: crypto, placeholder: "tron" },
    { key: "address", label: "Address", when: crypto, wide: true },
    { key: "holdings", label: "Holds tokens as an asset (lots and valuations)", kind: "bool", when: crypto },
    { key: "opening_date", label: "Opening balance date", kind: "date" },
    { key: "opening", label: "Opening balance", kind: "money" },
    { key: "archived", label: "Archived", kind: "bool" },
  ];
}

function newAccount(entity: string): Account {
  return { id: "", entity, name: "", kind: "bank", currency: "", bank: "", iban: "", number: "", bic: "", network: "", address: "", holdings: false, opening_date: "", opening: "0", archived: false };
}

export function Accounts() {
  const { meta, canAdmin, reloadMeta, entity, look, navigate } = useFin();
  const [open, setOpen] = useState<{ v: Account; isNew: boolean } | null>(null);
  const list = meta.accounts.filter((a) => !entity || a.entity === entity);
  const ents = meta.entities.filter((e) => !e.archived);
  return (
    <>
      <SectionHead title="Accounts">{canAdmin && <AddButton label="Add an account" disabled={!ents.length} onClick={() => setOpen({ v: newAccount(entity || ents[0]?.id || ""), isNew: true })} />}</SectionHead>
      {ents.length === 0 ? (
        <RecordTable items={[]} rowKey={() => ""} columns={[]} empty="Add an entity first; every account belongs to one." emptyIcon="company" />
      ) : (
        <RecordTable
          items={list}
          rowKey={(a) => a.id}
          dim={(a) => a.archived}
          onOpen={(a) => setOpen({ v: a, isNew: false })}
          empty="No accounts yet. Add the bank accounts, cards and wallets whose statements aefin reads."
          emptyIcon="money"
          columns={[
            { label: "Name", render: (a) => a.name },
            { label: "Entity", render: (a) => look.entityName(a.entity) },
            { label: "Kind", render: (a) => ACCOUNT_KINDS.find((k) => k.value === a.kind)?.label ?? a.kind },
            { label: "Currency", render: (a) => a.currency },
            { label: "Number", render: (a) => a.iban || a.number || a.address || "" },
            { label: "Opening", num: true, render: (a) => (d.isZero(a.opening || "0") ? "" : <Amount value={a.opening} currency={a.currency} />) },
          ]}
        />
      )}
      {open && (
        <RecordDialog
          title={open.isNew ? "Add an account" : open.v.name}
          value={open.v}
          fields={accountFields(ents)}
          isNew={open.isNew}
          disabled={!canAdmin}
          onClose={() => setOpen(null)}
          label={(a) => (open.isNew ? `${a.name} added` : `${a.name} saved`)}
          save={(a) => api.saveAccount({ ...a, id: a.id || slug(`${a.entity}-${a.name}`), currency: a.currency.toUpperCase(), iban: a.iban.replace(/\s+/g, "") }, open.isNew)}
          onSaved={() => void reloadMeta()}
          footerStart={
            !open.isNew ? (
              <button type="button" className="ui-btn ui-btn-ghost" onClick={() => navigate(`/setup/imports?account=${encodeURIComponent(open.v.id)}`)}>
                Statements
              </button>
            ) : undefined
          }
        />
      )}
    </>
  );
}

// ---------------- counterparties ----------------

function counterpartyFields(): FormField<Counterparty>[] {
  return [
    { key: "name", label: "Name", required: true, placeholder: "Example GmbH" },
    { key: "aliases", label: "Other names on statements", kind: "list", hint: "One per line; lines with any of them belong to this counterparty." },
    { key: "accounts", label: "Their account numbers", kind: "list" },
    { key: "reg_id", label: "Registration number" },
    { key: "vat_id", label: "VAT number" },
    { key: "country", label: "Country" },
    { key: "category", label: "Usual category", kind: "category" },
    { key: "related", label: "Related party (intercompany)", kind: "bool" },
    { key: "is_1099", label: "Gets a 1099", kind: "bool" },
    { key: "w8ben", label: "W-8BEN on file", kind: "bool" },
    { key: "note", label: "Note", kind: "textarea" },
  ];
}

export function Counterparties() {
  const { tick, canWrite, reloadMeta, look, navigate } = useFin();
  const load = useLoad(() => api.counterparties(), [tick]);
  const [q, setQ] = useState("");
  const [open, setOpen] = useState<{ v: Counterparty; isNew: boolean } | null>(null);
  const [merge, setMerge] = useState<Counterparty | null>(null);
  const reload = () => {
    void load.reload();
    void reloadMeta();
  };
  return (
    <>
      <SectionHead title="Counterparties">
        <input className="ui-input ui-input-small fin-search" type="search" placeholder="Find…" aria-label="Find a counterparty" value={q} onChange={(e) => setQ(e.target.value)} />
        {canWrite && <AddButton label="Add a counterparty" onClick={() => setOpen({ v: { id: "", name: "" }, isNew: true })} />}
      </SectionHead>
      <LoadView load={load}>
        {(all) => {
          const f = q.trim().toLowerCase();
          const list = f ? all.filter((c) => c.name.toLowerCase().includes(f) || (c.aliases ?? []).some((a) => a.toLowerCase().includes(f))) : all;
          return (
            <RecordTable
              items={list}
              rowKey={(c) => c.id}
              onOpen={(c) => setOpen({ v: c, isNew: false })}
              empty={f ? "No counterparty has this name." : "No counterparties yet. They appear as statements are imported."}
              emptyIcon="company"
              columns={[
                { label: "Name", render: (c) => c.name },
                { label: "Usual category", render: (c) => (c.category ? look.catLabel(c.category) : "") },
                { label: "Lines", num: true, render: (c) => <span className="ui-tnum">{c.stats?.count ?? 0}</span> },
                { label: "Total, USD", num: true, render: (c) => (c.stats ? <Amount value={c.stats.total_usd} currency="USD" /> : "") },
                { label: "Last", render: (c) => (c.stats?.last ? day(c.stats.last) : "") },
                { label: "", render: (c) => (c.related ? <Badge tone="neutral">Related</Badge> : c.crm_company ? <Badge tone="accent">CRM</Badge> : null) },
              ]}
            />
          );
        }}
      </LoadView>
      {open && (
        <RecordDialog
          title={open.isNew ? "Add a counterparty" : open.v.name}
          value={open.v}
          fields={counterpartyFields()}
          isNew={open.isNew}
          disabled={!canWrite}
          onClose={() => setOpen(null)}
          label={(c) => (open.isNew ? `${c.name} added` : `${c.name} saved`)}
          save={(c) => api.saveCounterparty({ ...c, id: c.id || slug(c.name) }, open.isNew)}
          onSaved={reload}
          extra={(c, set) => <CounterpartyExtra c={c} set={set} disabled={!canWrite} />}
          footerStart={
            !open.isNew ? (
              <>
                <button type="button" className="ui-btn ui-btn-ghost" onClick={() => navigate(`/txns?counterparty=${encodeURIComponent(open.v.id)}`)}>
                  Show the lines
                </button>
                {canWrite && (
                  <button
                    type="button"
                    className="ui-btn ui-btn-ghost"
                    onClick={() => {
                      setMerge(open.v);
                      setOpen(null);
                    }}
                  >
                    Merge into another
                  </button>
                )}
              </>
            ) : undefined
          }
        />
      )}
      {merge && <MergeDialog from={merge} all={load.data ?? []} onClose={() => setMerge(null)} onDone={reload} />}
    </>
  );
}

function CounterpartyExtra({ c, set, disabled }: { c: Counterparty; set: (c: Counterparty) => void; disabled: boolean }) {
  const ref = useState<{ current: HTMLButtonElement | null }>(() => ({ current: null }))[0];
  const [open, setOpen] = useState(false);
  return (
    <div className="fin-form-grid">
      <div className="fin-field">
        <span className="fin-label">CRM company</span>
        <CrmPicker value={c.crm_company ?? ""} onChange={(id) => set({ ...c, crm_company: id })} disabled={disabled} />
      </div>
      <div className="fin-field">
        <span className="fin-label">Usual dimensions</span>
        <span className="fin-inline-form">
          <DimChips
            dims={c.dims}
            onRemove={
              disabled
                ? undefined
                : (k) => {
                    const dims = { ...(c.dims ?? {}) };
                    delete dims[k];
                    set({ ...c, dims });
                  }
            }
          />
          {!disabled && (
            <button ref={(el) => void (ref.current = el)} type="button" className="ui-link-btn" onClick={() => setOpen(true)}>
              Add
            </button>
          )}
        </span>
        <DimPopover anchor={ref} open={open} onClose={() => setOpen(false)} onPick={(k, v) => set({ ...c, dims: { ...(c.dims ?? {}), [k]: v } })} />
      </div>
    </div>
  );
}

function MergeDialog({ from, all, onClose, onDone }: { from: Counterparty; all: Counterparty[]; onClose: () => void; onDone: () => void }) {
  const write = useWrite();
  const [into, setInto] = useState("");
  return (
    <Modal
      open
      onClose={onClose}
      title={`Merge ${from.name} into another counterparty`}
      footer={
        <>
          <button type="button" className="ui-btn" onClick={onClose}>
            Cancel
          </button>
          <button
            type="button"
            className="ui-btn ui-btn-primary"
            disabled={!into}
            onClick={() => {
              onClose();
              void write({ label: `${from.name} merged`, call: () => api.mergeCounterparty(from.id, into), onDone, onUndone: onDone });
            }}
          >
            Merge
          </button>
        </>
      }
    >
      <p>
        The lines, names and account numbers of {from.name} move to the chosen counterparty, and {from.name} disappears from the list.
      </p>
      <Select options={all.filter((c) => c.id !== from.id).map((c) => ({ value: c.id, label: c.name }))} value={into || null} onChange={(v) => setInto(v ?? "")} label="Merge into" placeholder="Choose the counterparty" />
    </Modal>
  );
}

// ---------------- contracts ----------------

function contractFields(entities: Entity[], customers: Option[]): FormField<Contract>[] {
  return [
    { key: "name", label: "Name", required: true, placeholder: "Support for Example GmbH" },
    { key: "entity", label: "Entity", kind: "select", options: entities.map((e) => ({ value: e.id, label: e.name })), required: true },
    { key: "customer", label: "Customer", kind: "select", options: customers, required: true },
    { key: "currency", label: "Currency", required: true, placeholder: "EUR" },
    { key: "monthly_value", label: "Monthly value", kind: "money" },
    { key: "one_time", label: "One-time value", kind: "money" },
    { key: "start", label: "Starts", kind: "month", required: true },
    { key: "end", label: "Ends", kind: "month" },
    {
      key: "billing",
      label: "Billed",
      kind: "select",
      required: true,
      options: opt([
        ["monthly", "Monthly"],
        ["quarterly", "Quarterly"],
        ["yearly", "Yearly"],
        ["once", "Once"],
      ]),
    },
    { key: "payment_days", label: "Paid in, days", kind: "number" },
    { key: "probability", label: "Probability", kind: "money", hint: "1 for a signed contract; 0.5 for an even chance." },
  ];
}

export function Contracts() {
  const { tick, canWrite, meta, look, access } = useFin();
  const write = useWrite();
  const { toast } = useToast();
  const load = useLoad(() => api.contracts(), [tick]);
  const [open, setOpen] = useState<{ v: Contract; isNew: boolean } | null>(null);
  const [syncing, setSyncing] = useState(false);
  const customers = meta.counterparties.map((c) => ({ value: c.id, label: c.name }));
  const ents = meta.entities.filter((e) => !e.archived);
  const sync = async () => {
    setSyncing(true);
    let deals: CrmDeal[];
    try {
      deals = await wonDeals(crmBase(access.links ?? []));
    } catch (e) {
      setSyncing(false);
      toast({ text: `The won deals could not be read from the CRM. ${errorText(e)}`, tone: "error" });
      return;
    }
    setSyncing(false);
    if (!deals.length) {
      toast({ text: "The CRM has no won deals." });
      return;
    }
    void write({
      label: `Contracts from ${plural(deals.length, "won deal")}`,
      call: () => api.crmSync(deals),
      onDone: (r) => {
        toast({ text: `${plural(r.created, "contract")} added, ${plural(r.updated, "contract")} updated from the CRM.` });
        void load.reload();
      },
      onUndone: () => void load.reload(),
      toast: false,
    });
  };
  return (
    <>
      <SectionHead title="Contracts">
        {canWrite && (
          <button type="button" className="ui-btn ui-btn-small" disabled={syncing} onClick={() => void sync()}>
            {syncing ? "Reading the CRM…" : "Bring won deals from the CRM"}
          </button>
        )}
        {canWrite && (
          <AddButton
            label="Add a contract"
            disabled={!ents.length}
            onClick={() => setOpen({ v: { id: "", entity: ents[0]?.id ?? "", customer: "", name: "", currency: ents[0]?.currency ?? "USD", monthly_value: "0", start: "", billing: "monthly", probability: "1" }, isNew: true })}
          />
        )}
      </SectionHead>
      <LoadView load={load}>
        {(list) => (
          <RecordTable
            items={list}
            rowKey={(c) => c.id}
            onOpen={(c) => setOpen({ v: c, isNew: false })}
            empty="No contracts yet. They feed the forecast; bring the won deals from the CRM or add one."
            emptyIcon="deal"
            columns={[
              { label: "Name", render: (c) => c.name },
              { label: "Customer", render: (c) => look.counterparty.get(c.customer)?.name ?? c.customer },
              { label: "Entity", render: (c) => look.entityName(c.entity) },
              { label: "Monthly", num: true, render: (c) => <Amount value={c.monthly_value} currency={c.currency} /> },
              { label: "Period", render: (c) => `${c.start}${c.end ? ` – ${c.end}` : " onwards"}` },
              { label: "Probability", num: true, render: (c) => <span className="ui-tnum">{Math.round(d.toNumber(c.probability) * 100)}%</span> },
              { label: "", render: (c) => (c.crm_deal ? <Badge tone="accent">CRM</Badge> : null) },
            ]}
          />
        )}
      </LoadView>
      {open && (
        <RecordDialog
          title={open.isNew ? "Add a contract" : open.v.name}
          value={open.v}
          fields={contractFields(ents, customers)}
          isNew={open.isNew}
          disabled={!canWrite}
          onClose={() => setOpen(null)}
          label={(c) => (open.isNew ? `${c.name} added` : `${c.name} saved`)}
          save={(c) => api.saveContract({ ...c, id: c.id || slug(c.name), currency: c.currency.toUpperCase() }, open.isNew)}
          onSaved={() => void load.reload()}
          footerStart={
            !open.isNew && canWrite ? (
              <button
                type="button"
                className="ui-btn ui-btn-ghost"
                onClick={() => {
                  const c = open.v;
                  setOpen(null);
                  void write({ label: `${c.name} deleted`, call: () => api.deleteContract(c.id), onDone: () => void load.reload(), onUndone: () => void load.reload() });
                }}
              >
                Delete
              </button>
            ) : undefined
          }
        />
      )}
    </>
  );
}

// ---------------- recurring ----------------

export const EVERY = opt([
  ["month", "Every month"],
  ["quarter", "Every quarter"],
  ["year", "Every year"],
  ["week", "Every week"],
]);

function recurringFields(entities: Entity[]): FormField<Recurring>[] {
  return [
    { key: "name", label: "Name", required: true, placeholder: "Office rent" },
    { key: "entity", label: "Entity", kind: "select", options: entities.map((e) => ({ value: e.id, label: e.name })), required: true },
    { key: "category", label: "Category", kind: "category", required: true },
    { key: "amount", label: "Amount", kind: "money", required: true, hint: "Negative for money out." },
    { key: "currency", label: "Currency", required: true },
    { key: "every", label: "How often", kind: "select", options: EVERY, required: true },
    { key: "day", label: "Day of the month", kind: "number" },
    { key: "start", label: "Starts", kind: "month", required: true },
    { key: "end", label: "Ends", kind: "month" },
  ];
}

export function RecurringSection() {
  const { tick, canWrite, meta, look } = useFin();
  const write = useWrite();
  const { toast } = useToast();
  const load = useLoad(() => api.recurring(), [tick]);
  const [open, setOpen] = useState<{ v: Recurring; isNew: boolean } | null>(null);
  const [found, setFound] = useState<Recurring[] | null>(null);
  const ents = meta.entities.filter((e) => !e.archived);
  const detect = async () => {
    try {
      const r = await api.detectRecurring();
      const items = Array.isArray(r) ? r : r.items;
      const have = new Set((load.data ?? []).map((x) => `${x.entity}|${x.category}|${x.name}`));
      setFound(items.filter((x) => !have.has(`${x.entity}|${x.category}|${x.name}`)));
    } catch (e) {
      toast({ text: `The history could not be searched. ${errorText(e)}`, tone: "error" });
    }
  };
  const total = useMemo(() => {
    const by = new Map<string, string>();
    for (const r of load.data ?? []) if (r.every === "month") by.set(r.currency, d.add(by.get(r.currency) ?? "0", r.amount));
    return [...by.entries()];
  }, [load.data]);
  return (
    <>
      <SectionHead title="Recurring payments">
        {canWrite && (
          <button type="button" className="ui-btn ui-btn-small" onClick={() => void detect()}>
            Find in the history
          </button>
        )}
        {canWrite && (
          <AddButton
            label="Add a payment"
            disabled={!ents.length}
            onClick={() => setOpen({ v: { id: "", entity: ents[0]?.id ?? "", name: "", category: "", amount: "", currency: ents[0]?.currency ?? "", every: "month", day: 1, start: "" }, isNew: true })}
          />
        )}
      </SectionHead>
      <LoadView load={load}>
        {(list) => (
          <>
            <RecordTable
              items={list}
              rowKey={(r) => r.id}
              onOpen={(r) => setOpen({ v: r, isNew: false })}
              empty="No recurring payments yet. They feed the forecast; find them in the history or add one."
              emptyIcon="calendar"
              columns={[
                { label: "Name", render: (r) => r.name },
                { label: "Entity", render: (r) => look.entityName(r.entity) },
                { label: "Category", render: (r) => look.catLabel(r.category) },
                { label: "Amount", num: true, render: (r) => <Amount value={r.amount} currency={r.currency} /> },
                { label: "How often", render: (r) => EVERY.find((e) => e.value === r.every)?.label ?? r.every },
                { label: "Period", render: (r) => `${r.start}${r.end ? ` – ${r.end}` : " onwards"}` },
              ]}
            />
            {total.length > 0 && <p className="ui-faint fin-pad">Monthly: {total.map(([c, v]) => money(v, c)).join(" · ")}</p>}
          </>
        )}
      </LoadView>
      {found && (
        <Modal open onClose={() => setFound(null)} title="Recurring payments found in the history" width={720}>
          {found.length === 0 ? (
            <p>Nothing new: every payment that repeats is already in the list.</p>
          ) : (
            <ul className="fin-proposals">
              {found.map((r, i) => (
                <li key={i}>
                  <span>
                    <strong>{r.name}</strong> · {look.entityName(r.entity)} · {look.catLabel(r.category)} · {money(r.amount, r.currency)} {EVERY.find((e) => e.value === r.every)?.label.toLowerCase()}
                  </span>
                  <button
                    type="button"
                    className="ui-btn ui-btn-small"
                    onClick={() => {
                      setFound((f) => (f ?? []).filter((_, k) => k !== i));
                      void write({ label: `${r.name} added`, call: () => api.saveRecurring({ ...r, id: r.id || slug(`${r.entity}-${r.name}`) }, true), onDone: () => void load.reload(), onUndone: () => void load.reload() });
                    }}
                  >
                    Add
                  </button>
                </li>
              ))}
            </ul>
          )}
        </Modal>
      )}
      {open && (
        <RecordDialog
          title={open.isNew ? "Add a recurring payment" : open.v.name}
          value={open.v}
          fields={recurringFields(ents)}
          isNew={open.isNew}
          disabled={!canWrite}
          onClose={() => setOpen(null)}
          label={(r) => (open.isNew ? `${r.name} added` : `${r.name} saved`)}
          save={(r) => api.saveRecurring({ ...r, id: r.id || slug(`${r.entity}-${r.name}`), currency: r.currency.toUpperCase(), day: Number(r.day) || 1 }, open.isNew)}
          onSaved={() => void load.reload()}
          footerStart={
            !open.isNew && canWrite ? (
              <button
                type="button"
                className="ui-btn ui-btn-ghost"
                onClick={() => {
                  const r = open.v;
                  setOpen(null);
                  void write({ label: `${r.name} deleted`, call: () => api.deleteRecurring(r.id), onDone: () => void load.reload(), onUndone: () => void load.reload() });
                }}
              >
                Delete
              </button>
            ) : undefined
          }
        />
      )}
    </>
  );
}
