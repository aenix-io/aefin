// Rules and templates. Rules apply in order, the first that matches wins:
// each row reads as a sentence, can be switched off, and moves with the
// arrows or Alt+Up/Down; a rule opens to edit its conditions and actions
// and to test them on the lines already imported. Templates are split
// recipes: shares or fixed amounts per category and dimensions.

import { useRef, useState } from "react";

import { Badge, Icon, IconButton, Modal, Skeleton } from "@kit";

import { api, errorText } from "../../api";
import * as d from "../../dec";
import { day, money, pct, plural } from "../../fmt";
import { CategoryButton, DimChips, DimPopover } from "../../parts/pickers";
import { ruleText } from "../../parts/rules";
import { useFin, useWrite } from "../../store";
import type { Rule, Template, TemplatePart, Txn } from "../../types";
import { AddButton, FormFields, SectionHead, slug, type FormField } from "./common";


export function Rules() {
  const { meta, canWrite, look, reloadMeta } = useFin();
  const write = useWrite();
  const [open, setOpen] = useState<{ v: Rule; isNew: boolean } | null>(null);
  const rules = [...meta.rules].sort((a, b) => a.priority - b.priority);
  const reorder = (r: Rule, dir: -1 | 1) => {
    const i = rules.findIndex((x) => x.id === r.id);
    const j = i + dir;
    if (j < 0 || j >= rules.length) return;
    void write({ label: `${r.name || "Rule"} moved ${dir < 0 ? "up" : "down"}`, call: () => api.reorderRule(r.id, rules[j].priority), onDone: () => void reloadMeta(), onUndone: () => void reloadMeta(), toast: false });
  };
  const toggle = (r: Rule) => void write({ label: `${r.name || "Rule"} ${r.enabled ? "switched off" : "switched on"}`, call: () => api.saveRule({ ...r, enabled: !r.enabled }, false), onDone: () => void reloadMeta(), onUndone: () => void reloadMeta() });
  return (
    <>
      <SectionHead title="Rules">
        {canWrite && <AddButton label="Add a rule" onClick={() => setOpen({ v: { id: "", name: "", priority: (rules.at(-1)?.priority ?? 0) + 10, enabled: true, when: {}, then: {} }, isNew: true })} />}
      </SectionHead>
      {rules.length === 0 ? (
        <p className="ui-faint fin-pad">No rules yet. Correct a line in Review and choose Make a rule, or add one here.</p>
      ) : (
        <ol className="fin-rules">
          {rules.map((r, i) => (
            <li
              key={r.id}
              className={`fin-rule${r.enabled ? "" : " fin-row-dim"}`}
              tabIndex={0}
              onKeyDown={(e) => {
                if (e.altKey && e.key === "ArrowUp" && canWrite) {
                  e.preventDefault();
                  reorder(r, -1);
                } else if (e.altKey && e.key === "ArrowDown" && canWrite) {
                  e.preventDefault();
                  reorder(r, 1);
                } else if (e.key === "Enter") setOpen({ v: r, isNew: false });
              }}
            >
              <span className="fin-rule-n ui-tnum">{i + 1}</span>
              <button type="button" className="fin-rule-text" onClick={() => setOpen({ v: r, isNew: false })}>
                <strong>{r.name || "Rule"}</strong>
                <span>{ruleText(r, look)}</span>
              </button>
              {r.from_txn && <Badge tone="neutral">From a correction</Badge>}
              {canWrite && (
                <span className="fin-row-actions">
                  <input type="checkbox" aria-label={`${r.name || "Rule"} is on`} checked={r.enabled} onChange={() => toggle(r)} />
                  <IconButton icon="arrow-up" label="Move up (Alt+Up)" disabled={i === 0} onClick={() => reorder(r, -1)} />
                  <IconButton icon="arrow-down" label="Move down (Alt+Down)" disabled={i === rules.length - 1} onClick={() => reorder(r, 1)} />
                </span>
              )}
            </li>
          ))}
        </ol>
      )}
      {open && <RuleDialog rule={open.v} isNew={open.isNew} onClose={() => setOpen(null)} />}
    </>
  );
}

interface RuleForm {
  name: string;
  entity: string;
  account: string;
  counterparty: string;
  counterparty_id: string;
  counterparty_account: string;
  description: string;
  description_regex: string;
  currency: string;
  direction: string;
  amount_min: string;
  amount_max: string;
  category: string;
  template: string;
  set_counterparty: string;
  cash_class: string;
}

function toForm(r: Rule): RuleForm {
  const w = r.when;
  return {
    name: r.name,
    entity: w.entity ?? "",
    account: w.account ?? "",
    counterparty: w.counterparty ?? "",
    counterparty_id: w.counterparty_id ?? "",
    counterparty_account: w.counterparty_account ?? "",
    description: w.description ?? "",
    description_regex: w.description_regex ?? "",
    currency: w.currency ?? "",
    direction: w.direction ?? "",
    amount_min: w.amount_min ?? "",
    amount_max: w.amount_max ?? "",
    category: r.then.category ?? "",
    template: r.then.template ?? "",
    set_counterparty: r.then.counterparty_id ?? "",
    cash_class: r.then.cash_class ?? "",
  };
}

/** fromForm: the rule a form describes, with empty conditions left out. */
export function fromForm(base: Rule, f: RuleForm, dims: Record<string, string>): Rule {
  const s = (v: string) => v.trim() || undefined;
  const n = (v: string) => (v.trim() ? (d.parseTyped(v) ?? undefined) : undefined);
  return {
    ...base,
    name: f.name.trim(),
    when: {
      entity: s(f.entity),
      account: s(f.account),
      counterparty: s(f.counterparty),
      counterparty_id: s(f.counterparty_id),
      counterparty_account: s(f.counterparty_account),
      description: s(f.description),
      description_regex: s(f.description_regex),
      currency: s(f.currency.toUpperCase()),
      direction: (s(f.direction) as "in" | "out" | undefined) ?? "",
      amount_min: n(f.amount_min) ?? null,
      amount_max: n(f.amount_max) ?? null,
    },
    then: {
      category: s(f.category),
      template: s(f.template),
      counterparty_id: s(f.set_counterparty),
      cash_class: s(f.cash_class),
      dims: Object.keys(dims).length ? dims : undefined,
    },
  };
}

function RuleDialog({ rule, isNew, onClose }: { rule: Rule; isNew: boolean; onClose: () => void }) {
  const { meta, canWrite, reloadMeta, look } = useFin();
  const write = useWrite();
  const [f, setF] = useState<RuleForm>(() => toForm(rule));
  const [dims, setDims] = useState<Record<string, string>>(rule.then.dims ?? {});
  const [test, setTest] = useState<{ matches: Txn[]; total: number } | "loading" | string | null>(null);
  const dimRef = useRef<HTMLButtonElement>(null);
  const [dimOpen, setDimOpen] = useState(false);
  const ents = meta.entities.map((e) => ({ value: e.id, label: e.name }));
  const cps = meta.counterparties.map((c) => ({ value: c.id, label: c.name }));
  const when: FormField<RuleForm>[] = [
    { key: "name", label: "Name", wide: true, placeholder: "Hosting from Example Cloud" },
    { key: "entity", label: "Entity", kind: "select", options: ents },
    { key: "account", label: "Account", kind: "select", options: meta.accounts.map((a) => ({ value: a.id, label: a.name })) },
    { key: "counterparty_id", label: "Counterparty is", kind: "select", options: cps },
    { key: "counterparty", label: "Counterparty name contains" },
    { key: "counterparty_account", label: "Counterparty account" },
    { key: "description", label: "Description contains" },
    { key: "description_regex", label: "Description matches (regular expression)" },
    { key: "currency", label: "Currency" },
    {
      key: "direction",
      label: "Direction",
      kind: "select",
      options: [
        { value: "in", label: "Money in" },
        { value: "out", label: "Money out" },
      ],
    },
    { key: "amount_min", label: "Amount from", kind: "money", hint: "Compared without the sign." },
    { key: "amount_max", label: "Amount to", kind: "money" },
  ];
  const then: FormField<RuleForm>[] = [
    { key: "category", label: "Set the category", kind: "category" },
    { key: "template", label: "Or split by template", kind: "select", options: meta.templates.map((t) => ({ value: t.id, label: t.name })) },
    { key: "set_counterparty", label: "Set the counterparty", kind: "select", options: cps },
    {
      key: "cash_class",
      label: "Cash flow class",
      kind: "select",
      options: [
        { value: "operating", label: "Operating" },
        { value: "investing", label: "Investing" },
        { value: "financing", label: "Financing" },
        { value: "transfer", label: "Transfer" },
      ],
    },
  ];
  const body = () => fromForm({ ...rule, id: rule.id || slug(f.name || `rule-${Date.now()}`) }, f, dims);
  const empty = !f.category && !f.template && !f.set_counterparty && !f.cash_class && !Object.keys(dims).length;
  const runTest = async () => {
    setTest("loading");
    try {
      setTest(await api.testRule(body()));
    } catch (e) {
      setTest(errorText(e));
    }
  };
  return (
    <Modal
      open
      onClose={onClose}
      title={isNew ? "Add a rule" : rule.name || "Rule"}
      width={760}
      footer={
        <>
          {!isNew && canWrite && (
            <button
              type="button"
              className="ui-btn ui-btn-ghost"
              onClick={() => {
                onClose();
                void write({ label: `${rule.name || "Rule"} deleted`, call: () => api.deleteRule(rule.id), onDone: () => void reloadMeta(), onUndone: () => void reloadMeta() });
              }}
            >
              Delete
            </button>
          )}
          <button type="button" className="ui-btn" onClick={() => void runTest()}>
            Test on imported lines
          </button>
          <span className="ui-toolbar-gap" />
          <button type="button" className="ui-btn" onClick={onClose}>
            {canWrite ? "Cancel" : "Close"}
          </button>
          {canWrite && (
            <button
              type="button"
              className="ui-btn ui-btn-primary"
              disabled={empty || !f.name.trim()}
              title={empty ? "Choose what the rule sets." : !f.name.trim() ? "Name the rule." : undefined}
              onClick={() => {
                const r = body();
                onClose();
                void write({
                  label: isNew ? `${r.name} added` : `${r.name} saved`,
                  call: () => api.saveRule(r, isNew),
                  onDone: () => void reloadMeta(),
                  onUndone: () => void reloadMeta(),
                  reapply: async (cur) => {
                    await api.saveRule({ ...r, version: (cur as Rule).version }, false);
                    await reloadMeta();
                  },
                });
              }}
            >
              {isNew ? "Add" : "Save"}
            </button>
          )}
        </>
      }
    >
      <h3 className="fin-psec-title">When a line</h3>
      <FormFields fields={when} value={f} onChange={setF} isNew problems={{}} disabled={!canWrite} />
      <h3 className="fin-psec-title">Then</h3>
      <FormFields fields={then} value={f} onChange={setF} isNew problems={{}} disabled={!canWrite} />
      <div className="fin-field">
        <span className="fin-label">Set dimensions</span>
        <span className="fin-inline-form">
          <DimChips
            dims={dims}
            onRemove={
              canWrite
                ? (k) => {
                    const x = { ...dims };
                    delete x[k];
                    setDims(x);
                  }
                : undefined
            }
          />
          {canWrite && (
            <button ref={dimRef} type="button" className="ui-link-btn" onClick={() => setDimOpen(true)}>
              Add
            </button>
          )}
        </span>
        <DimPopover anchor={dimRef} open={dimOpen} onClose={() => setDimOpen(false)} onPick={(k, v) => setDims({ ...dims, [k]: v })} />
      </div>
      <p className="ui-faint">{ruleText(body(), look)}</p>
      {test === "loading" ? (
        <Skeleton shape="text" count={3} />
      ) : typeof test === "string" ? (
        <p className="ui-danger-text">{test}</p>
      ) : test ? (
        <section className="fin-psec" aria-live="polite">
          <h3 className="fin-psec-title">The rule matches {plural(test.total, "line")}</h3>
          <ul className="fin-list">
            {test.matches.slice(0, 10).map((t) => (
              <li key={t.id}>
                <span>
                  {day(t.date)} · {t.counterparty || t.description}
                </span>
                <span className="ui-tnum">{money(t.amount, t.currency)}</span>
              </li>
            ))}
          </ul>
          {test.total > 10 && <p className="ui-faint">and {plural(test.total - 10, "more line")}</p>}
        </section>
      ) : null}
    </Modal>
  );
}

// ---------------- templates ----------------

export function Templates() {
  const { meta, canWrite, look } = useFin();
  const [open, setOpen] = useState<{ v: Template; isNew: boolean } | null>(null);
  return (
    <>
      <SectionHead title="Templates">{canWrite && <AddButton label="Add a template" onClick={() => setOpen({ v: { id: "", name: "", parts: [{ share: "1", category: "" }] }, isNew: true })} />}</SectionHead>
      {meta.templates.length === 0 ? (
        <p className="ui-faint fin-pad">No templates yet. Split a line and choose Save as template, or add one here.</p>
      ) : (
        <ul className="fin-cards">
          {meta.templates.map((t) => (
            <li key={t.id}>
              <button type="button" className="fin-card" onClick={() => setOpen({ v: t, isNew: false })}>
                <strong>{t.name}</strong>
                <span className="ui-faint">
                  {t.parts
                    .map((p) => `${p.amount ? money(p.amount, "") : pct(p.share ?? "0")} ${look.catName(p.category)}`)
                    .join(" + ")}
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}
      {open && <TemplateDialog t={open.v} isNew={open.isNew} onClose={() => setOpen(null)} />}
    </>
  );
}

/** templateProblems: what keeps a template from saving. */
export function templateProblems(t: Template): string[] {
  const out: string[] = [];
  if (!t.name.trim()) out.push("Name the template.");
  if (!t.parts.length) out.push("Add a part.");
  if (t.parts.some((p) => !p.category)) out.push("Every part needs a category.");
  const shares = t.parts.filter((p) => !p.amount);
  if (shares.length) {
    const sum = d.sum(shares.map((p) => p.share ?? "0"));
    if (d.cmp(sum, "1") !== 0) out.push(`The shares add up to ${pct(sum)}, not 100%.`);
  }
  return out;
}

function TemplateDialog({ t, isNew, onClose }: { t: Template; isNew: boolean; onClose: () => void }) {
  const { canWrite, reloadMeta } = useFin();
  const write = useWrite();
  const [v, setV] = useState<Template>(t);
  const setPart = (i: number, p: Partial<TemplatePart>) => setV((x) => ({ ...x, parts: x.parts.map((q, k) => (k === i ? { ...q, ...p } : q)) }));
  const problems = templateProblems(v);
  return (
    <Modal
      open
      onClose={onClose}
      title={isNew ? "Add a template" : t.name}
      width={720}
      footer={
        <>
          {!isNew && canWrite && (
            <button
              type="button"
              className="ui-btn ui-btn-ghost"
              onClick={() => {
                onClose();
                void write({ label: `${t.name} deleted`, call: () => api.deleteTemplate(t.id), onDone: () => void reloadMeta(), onUndone: () => void reloadMeta() });
              }}
            >
              Delete
            </button>
          )}
          <span className="ui-toolbar-gap" />
          <button type="button" className="ui-btn" onClick={onClose}>
            Cancel
          </button>
          {canWrite && (
            <button
              type="button"
              className="ui-btn ui-btn-primary"
              disabled={problems.length > 0}
              title={problems.join(" ")}
              onClick={() => {
                const body = { ...v, id: v.id || slug(v.name) };
                onClose();
                void write({ label: `${body.name} saved`, call: () => api.saveTemplate(body, isNew), onDone: () => void reloadMeta(), onUndone: () => void reloadMeta() });
              }}
            >
              {isNew ? "Add" : "Save"}
            </button>
          )}
        </>
      }
    >
      <label className="fin-label">
        Name
        <input className="ui-input" value={v.name} disabled={!canWrite} onChange={(e) => setV({ ...v, name: e.target.value })} />
      </label>
      <table className="fin-table fin-table-list">
        <thead>
          <tr>
            <th scope="col">Category</th>
            <th scope="col" className="fin-num">
              Share, %
            </th>
            <th scope="col" className="fin-num">
              Or a fixed amount
            </th>
            <th scope="col">Dimensions</th>
            <th scope="col">Memo</th>
            <th scope="col">
              <span className="ui-visually-hidden">Remove</span>
            </th>
          </tr>
        </thead>
        <tbody>
          {v.parts.map((p, i) => (
            <PartRow key={i} p={p} i={i} set={(x) => setPart(i, x)} remove={() => setV({ ...v, parts: v.parts.filter((_, k) => k !== i) })} disabled={!canWrite} />
          ))}
        </tbody>
      </table>
      {canWrite && (
        <button type="button" className="ui-btn ui-btn-small" onClick={() => setV({ ...v, parts: [...v.parts, { share: "0", category: "" }] })}>
          <Icon name="plus" size={14} /> Add a part
        </button>
      )}
      {problems.length > 0 && <p className="ui-danger-text">{problems.join(" ")}</p>}
    </Modal>
  );
}

function PartRow({ p, i, set, remove, disabled }: { p: TemplatePart; i: number; set: (p: Partial<TemplatePart>) => void; remove: () => void; disabled: boolean }) {
  const ref = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false);
  const [share, setShare] = useState(p.amount ? "" : d.mul(p.share ?? "0", "100").replace(/(\.\d*?)0+$/, "$1").replace(/\.$/, ""));
  return (
    <tr>
      <td>
        <CategoryButton value={p.category} onChange={(c) => set({ category: c })} disabled={disabled} />
      </td>
      <td className="fin-num">
        <input
          className="ui-input ui-input-small ui-tnum fin-amt-input"
          inputMode="decimal"
          aria-label={`Share of part ${i + 1}, percent`}
          value={share}
          disabled={disabled || !!p.amount}
          onChange={(e) => {
            setShare(e.target.value);
            const x = d.parseTyped(e.target.value);
            set({ share: x === null ? "0" : d.div(x, "100") });
          }}
        />
      </td>
      <td className="fin-num">
        <input className="ui-input ui-input-small ui-tnum fin-amt-input" inputMode="decimal" aria-label={`Fixed amount of part ${i + 1}`} value={p.amount ?? ""} disabled={disabled} onChange={(e) => set({ amount: e.target.value.trim() ? e.target.value : null })} />
      </td>
      <td>
        <span className="fin-inline-form">
          <DimChips
            dims={p.dims}
            onRemove={
              disabled
                ? undefined
                : (k) => {
                    const x = { ...(p.dims ?? {}) };
                    delete x[k];
                    set({ dims: x });
                  }
            }
          />
          {!disabled && (
            <button ref={ref} type="button" className="ui-link-btn" onClick={() => setOpen(true)}>
              Add
            </button>
          )}
        </span>
        <DimPopover anchor={ref} open={open} onClose={() => setOpen(false)} onPick={(k, v) => set({ dims: { ...(p.dims ?? {}), [k]: v } })} />
      </td>
      <td>
        <input className="ui-input ui-input-small" aria-label={`Memo of part ${i + 1}`} value={p.memo ?? ""} disabled={disabled} onChange={(e) => set({ memo: e.target.value })} />
      </td>
      <td>{!disabled && <IconButton icon="x" label={`Remove part ${i + 1}`} onClick={remove} />}</td>
    </tr>
  );
}
