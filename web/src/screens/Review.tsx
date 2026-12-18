// Review: the monthly queue of unconfirmed lines, keyboard first. J/K move,
// Space selects, Shift+J/K extend, Enter confirms, C sets the category in
// place, D a dimension, S splits in place, T applies a template, P pairs
// with the proposed leg, M matches the proposed invoice, N adds a note,
// O opens the detail panel, X skips, A confirms everything above a chosen
// confidence. A confirmed correction offers "Make a rule" right here.
// Confirming is the administrator's; editors set categories as
// suggestions, viewers read.

import { memo, useCallback, useEffect, useMemo, useReducer, useRef, useState } from "react";

import { Badge, EmptyState, Icon, Kbd, Popover, Segmented, Tooltip, useShortcut, useToast, type SegItem } from "@kit";

import { api, errorText } from "../api";
import { day, money, monthName, plural } from "../fmt";
import { Amount } from "../parts/Amount";
import { CategoryPopover, DimChips, DimPopover, TemplatePopover } from "../parts/pickers";
import { applyTemplate, toSplits } from "../parts/split";
import { SplitEditor } from "../parts/SplitEditor";
import { confidenceText, confidenceTone, ruleText, SOURCE_LABEL, sourceText } from "../parts/rules";
import { LoadView, PageHead } from "../parts/ui";
import { href } from "../routes";
import { useFin, useLoad, useWrite, undoTokens } from "../store";
import type { ReviewQueue, Rule, Split, Template, Txn } from "../types";
import { aboveConfidence, positions, QUEUE_START, queueReducer, targets } from "./review";
import { TxnPanel } from "./TxnPanel";

const PAGE = 300;

type Editing = { id: string; kind: "split" | "note" } | null;
type Pop = "category" | "dim" | "template" | "threshold" | null;

interface Offer {
  rule: Rule;
  template?: Template | null;
  would: number;
}

export function Review() {
  const { entity, route, tick } = useFin();
  const month = route.query.month ?? "";
  const load = useLoad(() => api.review(entity || undefined, month || undefined), [entity, month, tick]);
  return (
    <div className="fin-page fin-review">
      <LoadView load={load}>{(q) => <Queue queue={q} set={load.set} reload={() => void load.reload()} />}</LoadView>
    </div>
  );
}

function Queue({ queue, set, reload }: { queue: ReviewQueue; set: (fn: (q: ReviewQueue) => ReviewQueue) => void; reload: () => void }) {
  const { look, meta, route, navigate, entity, canWrite, canAdmin, setReviewCount } = useFin();
  const write = useWrite();
  const { toast, change } = useToast();
  const q = route.query;
  const [state, dispatch] = useReducer(queueReducer, QUEUE_START);
  const [editing, setEditing] = useState<Editing>(null);
  const [pop, setPop] = useState<Pop>(null);
  const [limit, setLimit] = useState(PAGE);
  const [offer, setOffer] = useState<Offer | null>(null);
  const [threshold, setThreshold] = useState("0.9");
  const [openId, setOpenId] = useState<string | null>(q.open ?? null);
  const corrected = useRef(new Set<string>());
  const anchor = useRef<HTMLElement | null>(null);
  const rowRefs = useRef(new Map<string, HTMLElement>());
  const catRefs = useRef(new Map<string, HTMLElement>());
  const rules = useMemo(() => new Map(meta.rules.map((r) => [r.id, r])), [meta.rules]);

  // ---- filters (in the URL) ----
  const setQ = (patch: Record<string, string | undefined>) => navigate(href("/review", { ...q, ...patch }), { replace: true });
  const minConf = q.conf ? Number(q.conf) : 0;
  const visible = useMemo(() => {
    const list = queue.items.filter(
      (t) =>
        (!q.account || t.account === q.account) &&
        (!q.source || (q.source === "none" ? !t.suggestion : t.suggestion?.source === q.source)) &&
        (!minConf || (t.suggestion?.confidence ?? 0) >= minConf),
    );
    return list.sort((a, b) => a.entity.localeCompare(b.entity) || a.date.localeCompare(b.date) || a.id.localeCompare(b.id));
  }, [queue.items, q.account, q.source, minConf]);
  const byId = useMemo(() => new Map(queue.items.map((t) => [t.id, t])), [queue.items]);

  useEffect(() => {
    dispatch({ type: "load", ids: visible.map((t) => t.id) });
  }, [visible]);
  useEffect(() => {
    setReviewCount(queue.items.length);
  }, [queue.items.length, setReviewCount]);

  const focusedId = state.ids[state.focus];
  useEffect(() => {
    if (focusedId) rowRefs.current.get(focusedId)?.scrollIntoView?.({ block: "nearest" });
    if (state.focus >= limit - 5) setLimit((l) => l + PAGE);
  }, [focusedId, state.focus, limit]);

  const setTxn = useCallback((t: Txn) => set((qq) => ({ ...qq, items: qq.items.map((x) => (x.id === t.id ? t : x)) })), [set]);
  const removeIds = (ids: string[]) => set((qq) => ({ ...qq, items: qq.items.filter((t) => !ids.includes(t.id)), counts: qq.counts }));

  // ---- actions ----
  const putSplits = (t: Txn, splits: Split[], label: string, corrected_ = true) => {
    if (corrected_) corrected.current.add(t.id);
    void write({
      label,
      apply: () => setTxn({ ...t, splits }),
      rollback: () => setTxn(t),
      call: () => api.putTxn(t.id, { version: t.version, splits }),
      onDone: (r) => setTxn(r.txn),
      onUndone: reload,
      toast: false,
      reapply: async (cur) => {
        const r = await api.putTxn(t.id, { version: (cur as Txn).version, splits });
        setTxn(r.txn);
      },
    });
  };

  const setCategory = (cat: string) => {
    const ids = targets(state);
    const list = ids.map((id) => byId.get(id)).filter((t): t is Txn => !!t);
    const multi = list.filter((t) => t.splits.length > 1);
    for (const t of list) {
      if (t.splits.length > 1) continue;
      putSplits(t, [{ ...(t.splits[0] ?? { amount: t.amount, category: "" }), amount: t.amount, category: cat }], `Category set to ${look.catName(cat)}`);
    }
    if (multi.length) toast({ text: `${plural(multi.length, "split line")} kept their parts; change those with S.`, ms: 4000 });
    if (list.length > 1) toast({ text: `${plural(list.length - multi.length, "line")} set to ${look.catName(cat)}.`, ms: 3000 });
  };

  const setDim = (kind: string, value: string) => {
    for (const id of targets(state)) {
      const t = byId.get(id);
      if (!t) continue;
      const base = t.splits.length ? t.splits : [{ amount: t.amount, category: "" }];
      putSplits(
        t,
        base.map((s) => ({ ...s, dims: { ...(s.dims ?? {}), [kind]: value } })),
        `${look.dim.get(kind)?.name ?? kind} set to ${look.dimName(kind, value)}`,
      );
    }
  };

  const applyTpl = (tplId: string) => {
    const tpl = look.template.get(tplId);
    for (const id of targets(state)) {
      const t = byId.get(id);
      if (!t) continue;
      const preview = tpl ? toSplits(applyTemplate(t.amount, t.currency, tpl)) : t.splits;
      corrected.current.add(t.id);
      void write({
        label: `Template ${tpl?.name ?? ""} applied`,
        apply: () => setTxn({ ...t, splits: preview }),
        rollback: () => setTxn(t),
        call: () => api.applyTemplate(t.id, t.version, tplId),
        onDone: (r) => setTxn(r.txn),
        onUndone: reload,
      });
    }
  };

  const confirm = async (ids: string[]) => {
    if (!canAdmin) {
      toast({ text: "Only an administrator confirms lines. Your categories are kept as suggestions.", ms: 4000 });
      return;
    }
    const list = ids.map((id) => byId.get(id)).filter((t): t is Txn => !!t);
    const missing = list.filter((t) => !t.splits.length || t.splits.some((s) => !s.category));
    if (missing.length) {
      toast({ text: `Set a category first: ${plural(missing.length, "line has", "lines have")} none.`, tone: "error", ms: 5000 });
      return;
    }
    if (!list.length) return;
    const where = positions(state, ids);
    const fixed = list.filter((t) => corrected.current.has(t.id));
    const items = list.map((t) => ({ id: t.id, version: t.version, splits: t.splits }));
    dispatch({ type: "remove", ids });
    removeIds(ids);
    try {
      const r = await api.confirm(items);
      change(
        list.length === 1 ? "Line confirmed" : `${plural(list.length, "line")} confirmed`,
        async () => {
          await undoTokens([r.undo]);
          set((qq) => ({ ...qq, items: [...qq.items, ...list] }));
          dispatch({ type: "restore", items: where });
          reload();
        },
      );
      if (r.rule_offer) {
        setOffer({ rule: r.rule_offer.rule, template: r.rule_offer.template, would: r.rule_offer.would_apply });
      } else if (fixed.length) {
        try {
          const draft = await api.ruleFromTxn(fixed[fixed.length - 1].id);
          if (draft.would_apply > 0 || draft.rule) setOffer({ rule: draft.rule, template: draft.template, would: draft.would_apply });
        } catch {
          // the offer is a convenience; the confirmation stands
        }
      }
      for (const t of list) corrected.current.delete(t.id);
    } catch (e) {
      set((qq) => ({ ...qq, items: [...qq.items, ...list.filter((t) => !qq.items.some((x) => x.id === t.id))] }));
      dispatch({ type: "restore", items: where });
      toast({ text: `The lines were not confirmed. ${errorText(e)}`, tone: "error", actions: [{ label: "Retry", run: () => void confirm(ids) }] });
    }
  };

  const pairFocused = () => {
    const id = focusedId;
    const p = queue.pairs.find((x) => x.out === id || x.in === id);
    if (!p) {
      toast({ text: "No transfer pair is proposed for this line.", ms: 3000 });
      return;
    }
    void write({ label: "Pair made", call: () => api.pair({ out: p.out, in: p.in, kind: p.kind, meaning: p.meaning }), onDone: reload, onUndone: reload });
  };

  const matchFocused = async () => {
    const id = focusedId;
    if (!id) return;
    try {
      const det = await api.txn(id);
      const m = det.proposals.matches[0];
      if (!m) {
        toast({ text: "No invoice matches this line.", ms: 3000 });
        return;
      }
      const names = m.invoices.map((iid) => det.invoices.find((i) => i.id === iid)?.number ?? iid).join(", ");
      void write({ label: `Matched to ${names}`, call: () => Promise.all(m.invoices.map((iid, k) => api.allocate({ txn: id, invoice: iid, amount: m.amounts[k] }))), onDone: reload, onUndone: reload });
    } catch (e) {
      toast({ text: `The invoices could not be read. ${errorText(e)}`, tone: "error" });
    }
  };

  const openPop = (p: Pop) => {
    if (!focusedId) return;
    anchor.current = catRefs.current.get(focusedId) ?? rowRefs.current.get(focusedId) ?? null;
    setPop(p);
  };

  // ---- keys ----
  const free = editing === null && pop === null && openId === null;
  const grp = "Review";
  useShortcut("j", () => dispatch({ type: "move", delta: 1 }), { label: "Next line", group: grp, enabled: free });
  useShortcut("down", () => dispatch({ type: "move", delta: 1 }), { label: "Next line", group: grp, enabled: free, id: "rv-down" });
  useShortcut("k", () => dispatch({ type: "move", delta: -1 }), { label: "Previous line", group: grp, enabled: free });
  useShortcut("up", () => dispatch({ type: "move", delta: -1 }), { label: "Previous line", group: grp, enabled: free, id: "rv-up" });
  useShortcut("shift+j", () => dispatch({ type: "extend", delta: 1 }), { label: "Extend the selection down", group: grp, enabled: free });
  useShortcut("shift+down", () => dispatch({ type: "extend", delta: 1 }), { label: "Extend the selection down", group: grp, enabled: free, id: "rv-sdown" });
  useShortcut("shift+k", () => dispatch({ type: "extend", delta: -1 }), { label: "Extend the selection up", group: grp, enabled: free });
  useShortcut("shift+up", () => dispatch({ type: "extend", delta: -1 }), { label: "Extend the selection up", group: grp, enabled: free, id: "rv-sup" });
  useShortcut("space", () => dispatch({ type: "toggle" }), { label: "Select the line", group: grp, enabled: free });
  useShortcut("mod+a", () => dispatch({ type: "selectAll" }), { label: "Select all lines", group: grp, enabled: free });
  useShortcut("escape", () => dispatch({ type: "clear" }), { label: "Clear the selection", group: grp, enabled: free && state.selected.length > 0 });
  useShortcut("enter", () => void confirm(targets(state)), { label: "Confirm the line or the selection", group: grp, enabled: free && canAdmin });
  useShortcut("c", () => openPop("category"), { label: "Set the category", group: grp, enabled: free && canWrite });
  useShortcut("d", () => openPop("dim"), { label: "Set a dimension", group: grp, enabled: free && canWrite });
  useShortcut("s", () => focusedId && setEditing({ id: focusedId, kind: "split" }), { label: "Split the line", group: grp, enabled: free && canWrite });
  useShortcut("t", () => openPop("template"), { label: "Apply a template", group: grp, enabled: free && canWrite && meta.templates.length > 0 });
  useShortcut("p", pairFocused, { label: "Pair with the proposed leg", group: grp, enabled: free && canWrite });
  useShortcut("m", () => void matchFocused(), { label: "Match to the proposed invoice", group: grp, enabled: free && canWrite });
  useShortcut("n", () => focusedId && setEditing({ id: focusedId, kind: "note" }), { label: "Add a note", group: grp, enabled: free && canWrite });
  useShortcut("o", () => focusedId && setOpenId(focusedId), { label: "Open the details", group: grp, enabled: free });
  useShortcut("x", () => dispatch({ type: "skip" }), { label: "Skip the line", group: grp, enabled: free });
  useShortcut("a", () => openPop("threshold"), { label: "Confirm all above a confidence", group: grp, enabled: free && canAdmin });

  const above = useMemo(() => aboveConfidence(visible, Number(threshold)), [visible, threshold]);
  const shown = state.ids.slice(0, limit).map((id) => byId.get(id)).filter((t): t is Txn => !!t);
  const total = queue.items.length;
  const accounts = useMemo(() => [...new Set(queue.items.map((t) => t.account))], [queue.items]);

  const head = (
    <PageHead
      title="Review"
      sub={
        total
          ? endSentence(`${plural(total, "line")} to confirm${entity ? ` in ${look.entityName(entity)}` : ""}${q.month ? `, ${monthName(q.month)}` : ""}`)
          : undefined
      }
    >
      {!canAdmin && <span className="fin-role-note">{canWrite ? "Only an administrator confirms; your categories are saved as suggestions." : "Read only: you can view the queue."}</span>}
      <Tooltip label="Keyboard shortcuts" shortcut="?">
        <span className="fin-keys-hint">
          <Kbd keys="j" /> <Kbd keys="k" /> move · <Kbd keys="enter" /> confirm · <Kbd keys="c" /> category · <Kbd keys="?" /> all keys
        </span>
      </Tooltip>
    </PageHead>
  );

  const filters = (
    <div className="fin-filters" role="group" aria-label="Filters">
      <input type="month" className="ui-input ui-input-small" aria-label="Month" value={q.month ?? ""} onChange={(e) => setQ({ month: e.target.value || undefined })} />
      <select className="ui-input ui-input-small" aria-label="Account" value={q.account ?? ""} onChange={(e) => setQ({ account: e.target.value || undefined })}>
        <option value="">All accounts</option>
        {accounts.map((a) => (
          <option key={a} value={a}>
            {look.accountName(a)}
          </option>
        ))}
      </select>
      <select className="ui-input ui-input-small" aria-label="Source of the suggestion" value={q.source ?? ""} onChange={(e) => setQ({ source: e.target.value || undefined })}>
        <option value="">Any source</option>
        {Object.entries(SOURCE_LABEL).map(([k, v]) => (
          <option key={k} value={k}>
            {v}
          </option>
        ))}
        <option value="none">No suggestion</option>
      </select>
      <select className="ui-input ui-input-small" aria-label="Lowest confidence" value={q.conf ?? ""} onChange={(e) => setQ({ conf: e.target.value || undefined })}>
        <option value="">Any confidence</option>
        <option value="0.95">95% and above</option>
        <option value="0.9">90% and above</option>
        <option value="0.7">70% and above</option>
      </select>
      {(q.month || q.account || q.source || q.conf) && (
        <button type="button" className="ui-link-btn" onClick={() => setQ({ month: undefined, account: undefined, source: undefined, conf: undefined })}>
          Clear filters
        </button>
      )}
      <span className="ui-toolbar-gap" />
      {state.selected.length > 0 && <span className="fin-sel-count">{plural(state.selected.length, "line")} selected</span>}
      {canAdmin && total > 0 && (
        <button type="button" className="ui-btn ui-btn-small" onClick={() => openPop("threshold")} title="Confirm all above a confidence (A)">
          Confirm the sure ones
        </button>
      )}
    </div>
  );

  if (!total) {
    return (
      <>
        {head}
        {filters}
        <EmptyState
          icon="check"
          text={q.month || entity ? "Every line of this period is confirmed." : "Every line is confirmed. New statements bring new lines here."}
          primary={canWrite ? { label: "Upload a statement", run: () => navigate("/setup/imports") } : undefined}
        />
      </>
    );
  }

  let lastGroup = "";
  const counts = new Map(queue.counts.map((c) => [`${c.entity}|${c.month}`, c.count]));

  return (
    <>
      {head}
      {filters}
      {offer && (
        <RuleOffer
          offer={offer}
          onClose={() => setOffer(null)}
          onSaved={() => {
            setOffer(null);
            reload();
          }}
        />
      )}
      {visible.length === 0 ? (
        <EmptyState icon="filter" text="No line matches these filters." primary={{ label: "Clear filters", run: () => setQ({ month: undefined, account: undefined, source: undefined, conf: undefined }) }} />
      ) : (
        <div className="fin-queue" role="region" aria-label="Lines to review">
          {shown.map((t, i) => {
            const g = `${t.entity}|${t.date.slice(0, 7)}`;
            const header = g !== lastGroup;
            lastGroup = g;
            const ed = editing?.id === t.id ? editing.kind : null;
            return (
              <div key={t.id} className="fin-qitem">
                {header && (
                  <div className="fin-qgroup" role="presentation">
                    <span>
                      {look.entityName(t.entity)} · {monthName(t.date.slice(0, 7))}
                    </span>
                    <span className="ui-faint ui-tnum">{plural(counts.get(g) ?? visible.filter((x) => x.entity === t.entity && x.date.startsWith(t.date.slice(0, 7))).length, "line")}</span>
                  </div>
                )}
                <QRow
                  t={t}
                  index={i}
                  focused={i === state.focus}
                  selected={state.selected.includes(t.id)}
                  skipped={state.skipped.includes(t.id)}
                  rules={rules}
                  rowRef={(el) => (el ? rowRefs.current.set(t.id, el) : rowRefs.current.delete(t.id))}
                  catRef={(el) => (el ? catRefs.current.set(t.id, el) : catRefs.current.delete(t.id))}
                  onFocus={() => dispatch({ type: "focus", index: i })}
                  onToggle={() => {
                    dispatch({ type: "focus", index: i });
                    dispatch({ type: "toggle" });
                  }}
                  onCategory={
                    canWrite
                      ? () => {
                          dispatch({ type: "focus", index: i });
                          anchor.current = catRefs.current.get(t.id) ?? null;
                          setPop("category");
                        }
                      : undefined
                  }
                  onOpen={() => setOpenId(t.id)}
                />
                {ed === "split" && (
                  <div className="fin-qedit">
                    <SplitEditor
                      total={t.amount}
                      currency={t.currency}
                      splits={t.splits}
                      onCancel={() => setEditing(null)}
                      onSave={(splits) => {
                        setEditing(null);
                        putSplits(t, splits, "Split saved");
                      }}
                    />
                  </div>
                )}
                {ed === "note" && (
                  <NoteEditor
                    t={t}
                    onDone={(note) => {
                      setEditing(null);
                      if (note === null || note === (t.note ?? "")) return;
                      void write({ label: "Note saved", apply: () => setTxn({ ...t, note }), rollback: () => setTxn(t), call: () => api.putTxn(t.id, { version: t.version, note }), onDone: (r) => setTxn(r.txn), onUndone: reload });
                    }}
                  />
                )}
              </div>
            );
          })}
          {state.ids.length > limit && (
            <button type="button" className="ui-btn fin-more" onClick={() => setLimit((l) => l + PAGE)}>
              Show {Math.min(PAGE, state.ids.length - limit)} more of {state.ids.length - limit}
            </button>
          )}
        </div>
      )}
      <CategoryPopover anchor={anchor} open={pop === "category"} onClose={() => setPop(null)} onPick={(id) => setCategory(id)} value={focusedId ? byId.get(focusedId)?.splits[0]?.category : undefined} />
      <DimPopover anchor={anchor} open={pop === "dim"} onClose={() => setPop(null)} onPick={setDim} />
      <TemplatePopover anchor={anchor} open={pop === "template"} onClose={() => setPop(null)} onPick={(id) => applyTpl(id)} />
      <Popover open={pop === "threshold"} onClose={() => setPop(null)} anchor={anchor} label="Confirm the sure ones" width={320}>
        <div className="fin-pop-form">
          <p>Confirm every line whose suggestion is at least this sure.</p>
          <Segmented<string>
            label="Lowest confidence"
            value={threshold}
            onChange={setThreshold}
            items={(["0.95", "0.9", "0.8", "0.7"] as const).map((v): SegItem<string> => ({ id: v, label: `${Number(v) * 100}%` }))}
          />
          <button
            type="button"
            className="ui-btn ui-btn-primary"
            disabled={!above.length}
            autoFocus
            onClick={() => {
              setPop(null);
              void confirm(above.map((t) => t.id));
            }}
          >
            {above.length ? `Confirm ${plural(above.length, "line")}` : "No line is that sure"}
          </button>
        </div>
      </Popover>
      {openId && (
        <TxnPanel
          id={openId}
          onClose={() => setOpenId(null)}
          onNext={() => {
            const i = state.ids.indexOf(openId);
            if (i >= 0 && i < state.ids.length - 1) setOpenId(state.ids[i + 1]);
          }}
          onPrev={() => {
            const i = state.ids.indexOf(openId);
            if (i > 0) setOpenId(state.ids[i - 1]);
          }}
          position={`${state.ids.indexOf(openId) + 1} of ${state.ids.length}`}
          onChanged={setTxn}
        />
      )}
    </>
  );
}

interface QRowProps {
  t: Txn;
  index: number;
  focused: boolean;
  selected: boolean;
  skipped: boolean;
  rules: ReadonlyMap<string, Rule>;
  rowRef: (el: HTMLElement | null) => void;
  catRef: (el: HTMLElement | null) => void;
  onFocus: () => void;
  onToggle: () => void;
  onCategory?: () => void;
  onOpen: () => void;
}

const QRow = memo(function QRow({ t, focused, selected, skipped, rules, rowRef, catRef, onFocus, onToggle, onCategory, onOpen }: QRowProps) {
  const { look } = useFin();
  const cat = t.splits.length > 1 ? `${t.splits.length} parts` : look.catLabel(t.splits[0]?.category);
  const dims = t.splits.length === 1 ? t.splits[0].dims : undefined;
  const ent = look.entity.get(t.entity);
  return (
    <div
      ref={rowRef}
      id={`rv-${t.id}`}
      role="group"
      aria-label={`${t.counterparty || t.description || t.id}, ${money(t.amount, t.currency)}${selected ? ", selected" : ""}`}
      aria-current={focused || undefined}
      className={`fin-qrow${focused ? " fin-qrow-focus" : ""}${selected ? " fin-qrow-sel" : ""}${skipped ? " fin-qrow-skip" : ""}`}
      onClick={onFocus}
      onDoubleClick={onOpen}
    >
      <input type="checkbox" className="fin-qcheck" checked={selected} aria-label={`Select ${t.counterparty || t.description || t.id}`} onChange={onToggle} onClick={(e) => e.stopPropagation()} tabIndex={-1} />
      <span className="fin-qdate ui-tnum">{day(t.date, t.date)}</span>
      <span className="fin-qacct ui-ellipsis">{look.accountName(t.account)}</span>
      <span className="fin-qwho ui-ellipsis">
        <strong>{t.counterparty || look.counterparty.get(t.counterparty_id ?? "")?.name || "—"}</strong>
        <span className="ui-faint"> {t.description}</span>
      </span>
      <span className="fin-qamt">
        <Amount value={t.amount} currency={t.currency} />
        {t.currency !== "USD" && <Amount value={t.usd_amount} currency="USD" className="fin-amount-sub" />}
        {ent && ent.currency !== t.currency && ent.currency !== "USD" && <Amount value={t.entity_amount} currency={ent.currency} className="fin-amount-sub" />}
      </span>
      <span className="fin-qcat">
        <button
          ref={catRef as (el: HTMLButtonElement | null) => void}
          type="button"
          className="fin-cat-btn"
          tabIndex={-1}
          disabled={!onCategory}
          onClick={(e) => {
            e.stopPropagation();
            onCategory?.();
          }}
          aria-label={`Category: ${cat || "not set"}`}
        >
          {cat ? <span className="fin-cat-name">{cat}</span> : <span className="ui-placeholder">No category</span>}
        </button>
        {t.suggestion && (
          <span className="fin-qsrc">
            <span className="ui-faint">{sourceText(t.suggestion, rules)}</span>
            <Badge tone={confidenceTone(t.suggestion.confidence)}>{confidenceText(t.suggestion.confidence)}</Badge>
          </span>
        )}
      </span>
      <span className="fin-qdims">
        <DimChips dims={dims} />
        {t.note && <Icon name="note" size={14} label={t.note} />}
        {t.pair && <Icon name="split" size={14} label="Paired" />}
      </span>
    </div>
  );
});

function NoteEditor({ t, onDone }: { t: Txn; onDone: (note: string | null) => void }) {
  const [v, setV] = useState(t.note ?? "");
  return (
    <div className="fin-qedit fin-inline-form">
      <input
        className="ui-input ui-input-small"
        aria-label="Note"
        placeholder="Note for this line"
        autoFocus
        value={v}
        onChange={(e) => setV(e.target.value)}
        onKeyDown={(e) => {
          e.stopPropagation();
          if (e.key === "Enter") {
            e.preventDefault();
            onDone(v);
          } else if (e.key === "Escape") {
            e.preventDefault();
            onDone(null);
          }
        }}
        onBlur={() => onDone(v)}
      />
      <span className="ui-faint">
        <Kbd keys="enter" /> save · <Kbd keys="escape" /> cancel
      </span>
    </div>
  );
}

/** RuleOffer: "Make a rule" from a confirmed correction, shown in place
 *  with how many lines it would apply to. */
function RuleOffer({ offer, onClose, onSaved }: { offer: Offer; onClose: () => void; onSaved: () => void }) {
  const { look, reloadMeta, canWrite, meta } = useFin();
  const write = useWrite();
  const [name, setName] = useState(offer.rule.name || "");
  const [busy, setBusy] = useState(false);
  useShortcut("escape", onClose, { label: "Not now", group: "Review", id: "rv-offer-esc" });
  if (!canWrite) return null;
  const save = async () => {
    setBusy(true);
    try {
      await write({
        label: "Rule made",
        call: async () => {
          let rule: Rule = { ...offer.rule, name: name || offer.rule.name, enabled: true };
          const tokens: string[] = [];
          if (offer.template && !look.template.has(offer.template.id)) {
            const tr = await api.saveTemplate(offer.template, true);
            tokens.push(tr.undo);
            rule = { ...rule, then: { ...rule.then, template: tr.template.id } };
          }
          const r = await api.saveRule(rule, !rule.id || !meta.rules.some((x) => x.id === rule.id));
          return [...tokens.map((undo) => ({ undo })), r];
        },
        onDone: () => {
          void reloadMeta();
          onSaved();
        },
        onUndone: () => void reloadMeta(),
      });
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="fin-offer" role="region" aria-label="Make a rule">
      <Icon name="sparkle" size={16} />
      <div className="fin-offer-text">
        <span>{ruleText(offer.rule, look)}</span>
        <span className="ui-faint">{offer.would > 0 ? `It would apply to ${plural(offer.would, "line")} now.` : "It would apply to the next lines like this."}</span>
      </div>
      <input className="ui-input ui-input-small" aria-label="Rule name" placeholder="Rule name" value={name} onChange={(e) => setName(e.target.value)} />
      <button type="button" className="ui-btn ui-btn-small ui-btn-primary" disabled={busy} onClick={() => void save()}>
        Make a rule
      </button>
      <button type="button" className="ui-btn ui-btn-small ui-btn-ghost" onClick={onClose}>
        Not now
      </button>
    </div>
  );
}

/** endSentence ends a sentence with a full stop unless it already ends
 * with one (an entity name such as "Demo Labs s.r.o."). */
export function endSentence(s: string): string {
  return s.endsWith(".") ? s : s + ".";
}
