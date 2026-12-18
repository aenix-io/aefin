// SplitEditor: a payment turned into an editable table of parts in place
// (Review and the transaction panel). Typing a share computes the amount,
// editing an amount puts the remainder into the last row, and the footer
// says "Left to split" in red until the parts equal the bank amount.
// Enter saves, Esc cancels.

import { useRef, useState, type KeyboardEvent } from "react";

import { Icon, IconButton, useToast } from "@kit";

import { api, errorText } from "../api";
import * as d from "../dec";
import { money } from "../fmt";
import { useFin } from "../store";
import type { Split } from "../types";
import { Amount } from "./Amount";
import { CategoryButton, DimChips, DimPopover } from "./pickers";
import * as sp from "./split";

export interface SplitEditorProps {
  total: string;
  currency: string;
  splits: Split[];
  onSave: (splits: Split[]) => void;
  onCancel: () => void;
  /** busy: a save is in flight. */
  busy?: boolean;
}

export function SplitEditor({ total, currency, splits, onSave, onCancel, busy }: SplitEditorProps) {
  const { canWrite, reloadMeta } = useFin();
  const { toast } = useToast();
  const [state, setState] = useState(() => sp.fromSplits(total, currency, splits.length > 1 || !splits[0] ? splits : [{ ...splits[0], amount: total }]));
  const [texts, setTexts] = useState<Record<string, string>>({});
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [dimRow, setDimRow] = useState<number | null>(null);
  const [tplName, setTplName] = useState<string | null>(null);
  const dimRefs = useRef<(HTMLButtonElement | null)[]>([]);
  const dimAnchor = useRef<HTMLElement | null>(null);
  const rest = sp.left(state);
  const problems = sp.problems(state);

  const typed = (i: number, field: "amount" | "share", text: string) => {
    const key = `${i}:${field}`;
    setTexts((t) => ({ ...t, [key]: text }));
    if (text.trim() === "") {
      return;
    }
    const r = field === "amount" ? sp.setAmount(state, i, text) : sp.setShare(state, i, text);
    if (r.error) {
      setErrors((e) => ({ ...e, [key]: r.error as string }));
    } else {
      setErrors((e) => {
        const n = { ...e };
        delete n[key];
        return n;
      });
      setState(r.state);
    }
  };
  const blur = (i: number, field: "amount" | "share") => {
    const key = `${i}:${field}`;
    setTexts((t) => {
      const n = { ...t };
      delete n[key];
      return n;
    });
  };
  const save = () => {
    if (problems.length === 0 && !busy) {
      onSave(sp.toSplits(state));
    }
  };
  const onKey = (e: KeyboardEvent) => {
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      onCancel();
    } else if (e.key === "Enter" && !e.shiftKey && (e.target as HTMLElement).tagName === "INPUT") {
      e.preventDefault();
      e.stopPropagation();
      save();
    }
  };

  const saveTemplate = async () => {
    const name = (tplName ?? "").trim();
    if (!name) {
      return;
    }
    try {
      await api.saveTemplate(sp.toTemplate(state, name), true);
      await reloadMeta();
      toast({ text: `Template ${name} saved.`, ms: 3000 });
      setTplName(null);
    } catch (e) {
      toast({ text: `The template was not saved. ${errorText(e)}`, tone: "error" });
    }
  };

  return (
    <div className="fin-split" onKeyDown={onKey} role="group" aria-label="Split the payment">
      <table className="fin-split-table">
        <thead>
          <tr>
            <th scope="col">Amount</th>
            <th scope="col">Share</th>
            <th scope="col">Category</th>
            <th scope="col">Dimensions</th>
            <th scope="col">Memo</th>
            <th scope="col">
              <span className="ui-visually-hidden">Remove</span>
            </th>
          </tr>
        </thead>
        <tbody>
          {state.rows.map((r, i) => {
            const shareText = texts[`${i}:share`] ?? (r.share ? `${r.share}` : "");
            const amountText = texts[`${i}:amount`] ?? d.round(r.amount, state.places);
            return (
              <tr key={i}>
                <td>
                  <input
                    className={`ui-input ui-input-small fin-num-input${errors[`${i}:amount`] ? " ui-invalid" : ""}`}
                    aria-label={`Amount of part ${i + 1}`}
                    aria-invalid={!!errors[`${i}:amount`]}
                    title={errors[`${i}:amount`]}
                    inputMode="decimal"
                    value={amountText}
                    autoFocus={i === 0}
                    onChange={(e) => typed(i, "amount", e.target.value)}
                    onBlur={() => blur(i, "amount")}
                  />
                </td>
                <td>
                  <span className="fin-share">
                    <input
                      className={`ui-input ui-input-small fin-share-input${errors[`${i}:share`] ? " ui-invalid" : ""}`}
                      aria-label={`Share of part ${i + 1}, percent`}
                      aria-invalid={!!errors[`${i}:share`]}
                      title={errors[`${i}:share`]}
                      inputMode="decimal"
                      placeholder={d.isZero(state.total) ? "" : d.round(d.mul(d.shareOf(r.amount, state.total), "100"), 1)}
                      value={shareText}
                      onChange={(e) => typed(i, "share", e.target.value)}
                      onBlur={() => blur(i, "share")}
                    />
                    %
                  </span>
                </td>
                <td>
                  <CategoryButton value={r.category} onChange={(id) => setState((s) => sp.setCategory(s, i, id))} label={`Category of part ${i + 1}`} />
                </td>
                <td>
                  <DimChips dims={r.dims} onRemove={(k) => setState((s) => sp.setDim(s, i, k, ""))} />
                  <button
                    ref={(el) => {
                      dimRefs.current[i] = el;
                    }}
                    type="button"
                    className="ui-link-btn"
                    onClick={() => {
                      dimAnchor.current = dimRefs.current[i];
                      setDimRow(i);
                    }}
                  >
                    <Icon name="plus" size={12} /> Dimension
                  </button>
                </td>
                <td>
                  <input className="ui-input ui-input-small" aria-label={`Memo of part ${i + 1}`} value={r.memo} onChange={(e) => setState((s) => sp.setMemo(s, i, e.target.value))} />
                </td>
                <td>{state.rows.length > 1 && <IconButton icon="x" label={`Remove part ${i + 1}`} onClick={() => setState((s) => sp.removeRow(s, i))} />}</td>
              </tr>
            );
          })}
        </tbody>
      </table>
      <DimPopover
        anchor={dimAnchor}
        open={dimRow !== null}
        onClose={() => setDimRow(null)}
        onPick={(kind, value) => {
          if (dimRow !== null) {
            setState((s) => sp.setDim(s, dimRow, kind, value));
          }
        }}
      />
      <div className="fin-split-foot">
        <button type="button" className="ui-btn ui-btn-small" onClick={() => setState((s) => sp.addRow(s))}>
          <Icon name="plus" size={14} /> Add a part
        </button>
        <span className={`fin-split-left ui-tnum${d.isZero(rest) ? "" : " fin-neg"}`} aria-live="polite">
          {d.isZero(rest) ? `Split in full: ${money(state.total, currency)}` : `Left to split: ${money(rest, currency)}`}
        </span>
        <span className="ui-toolbar-gap" />
        {canWrite &&
          (tplName === null ? (
            <button type="button" className="ui-btn ui-btn-small ui-btn-ghost" disabled={problems.length > 0} onClick={() => setTplName("")}>
              Save as template
            </button>
          ) : (
            <span className="fin-inline-form">
              <input
                className="ui-input ui-input-small"
                aria-label="Template name"
                placeholder="Template name"
                autoFocus
                value={tplName}
                onChange={(e) => setTplName(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === "Enter") {
                    e.preventDefault();
                    e.stopPropagation();
                    void saveTemplate();
                  } else if (e.key === "Escape") {
                    e.stopPropagation();
                    setTplName(null);
                  }
                }}
              />
              <button type="button" className="ui-btn ui-btn-small" onClick={() => void saveTemplate()}>
                Save template
              </button>
            </span>
          ))}
        <button type="button" className="ui-btn ui-btn-small" onClick={onCancel}>
          Cancel
        </button>
        <button type="button" className="ui-btn ui-btn-small ui-btn-primary" disabled={problems.length > 0 || busy} title={problems.join(" ")} onClick={save}>
          Save split
        </button>
      </div>
      <p className="fin-split-total ui-faint">
        Bank amount <Amount value={state.total} currency={currency} />
        {problems.length > 0 && <span className="ui-visually-hidden">{problems.join(" ")}</span>}
      </p>
    </div>
  );
}
