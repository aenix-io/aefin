// The pieces Setup sections share: a list of records with an Add button
// and a form in a dialog built from a field list, saved with the
// optimistic write (undo, the 409 dialog, field problems under the fields).

import { useEffect, useState, type ReactNode } from "react";

import { EmptyState, Icon, Modal, Select, type IconName, type Option } from "@kit";

import { ApiError } from "../../api";
import * as d from "../../dec";
import { CategoryButton } from "../../parts/pickers";
import { Field, problemsByPath } from "../../parts/ui";
import { useWrite } from "../../store";

export type FieldKind = "text" | "select" | "bool" | "date" | "month" | "money" | "number" | "textarea" | "category" | "list";

export interface FormField<T> {
  key: keyof T & string;
  label: string;
  kind?: FieldKind;
  options?: Option[];
  hint?: string;
  wide?: boolean;
  /** fixed: shown but not changed once the record exists (its id). */
  fixed?: boolean;
  required?: boolean;
  placeholder?: string;
  when?: (v: T) => boolean;
}

/** slug: an id from a name: lower case letters, digits and dashes. */
export function slug(name: string): string {
  return name
    .normalize("NFKD")
    .replace(/[\u0300-\u036f]/g, "")
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, 40);
}

/** missing: the labels of required fields left empty. */
export function missing<T>(fields: readonly FormField<T>[], v: T): string[] {
  return fields.filter((f) => f.required && (!f.when || f.when(v)) && !String((v as Record<string, unknown>)[f.key] ?? "").trim()).map((f) => f.label);
}

export function FormFields<T>({ fields, value, onChange, isNew, problems, disabled }: { fields: readonly FormField<T>[]; value: T; onChange: (v: T) => void; isNew: boolean; problems: Record<string, string>; disabled?: boolean }) {
  const rec = value as Record<string, unknown>;
  const set = (k: string, x: unknown) => onChange({ ...(value as object), [k]: x } as T);
  return (
    <div className="fin-form-grid">
      {fields
        .filter((f) => !f.when || f.when(value))
        .map((f) => {
          const off = disabled || (f.fixed && !isNew);
          const v = rec[f.key];
          const kind = f.kind ?? "text";
          if (kind === "bool") {
            return (
              <label key={f.key} className="fin-check-field">
                <input type="checkbox" checked={!!v} disabled={off} onChange={(e) => set(f.key, e.target.checked)} />
                {f.label}
                {f.hint && <span className="fin-hint">{f.hint}</span>}
              </label>
            );
          }
          return (
            <Field key={f.key} label={f.label} hint={f.hint} wide={f.wide || kind === "textarea" || kind === "list"} error={problems[f.key]}>
              {(id) =>
                kind === "select" ? (
                  <select id={id} className="ui-input" value={String(v ?? "")} disabled={off} onChange={(e) => set(f.key, e.target.value)}>
                    {!f.required && <option value="">—</option>}
                    {(f.options ?? []).map((o) => (
                      <option key={o.value} value={o.value}>
                        {o.label}
                      </option>
                    ))}
                  </select>
                ) : kind === "category" ? (
                  <CategoryButton value={String(v ?? "")} onChange={(x) => set(f.key, x)} disabled={off} label={f.label} />
                ) : kind === "textarea" ? (
                  <textarea id={id} className="ui-input" rows={3} value={String(v ?? "")} disabled={off} onChange={(e) => set(f.key, e.target.value)} />
                ) : kind === "list" ? (
                  <textarea id={id} className="ui-input" rows={2} value={((v as string[] | undefined) ?? []).join("\n")} placeholder={f.placeholder ?? "One per line"} disabled={off} onChange={(e) => set(f.key, e.target.value.split("\n"))} />
                ) : (
                  <input
                    id={id}
                    className={`ui-input${kind === "money" || kind === "number" ? " ui-tnum" : ""}`}
                    type={kind === "date" ? "date" : kind === "month" ? "month" : "text"}
                    inputMode={kind === "money" ? "decimal" : kind === "number" ? "numeric" : undefined}
                    value={v === null || v === undefined ? "" : String(v)}
                    placeholder={f.placeholder}
                    disabled={off}
                    onChange={(e) => set(f.key, kind === "number" ? (e.target.value === "" ? undefined : Number(e.target.value)) : e.target.value)}
                  />
                )
              }
            </Field>
          );
        })}
    </div>
  );
}

/** clean: trims texts, drops empty list lines and normalises money fields
 *  to exact decimals before a save. */
export function clean<T>(fields: readonly FormField<T>[], v: T): T {
  const out: Record<string, unknown> = { ...(v as object) };
  for (const f of fields) {
    const x = out[f.key];
    if (f.kind === "money" && typeof x === "string") out[f.key] = x.trim() ? (d.parseTyped(x) ?? x) : "0";
    else if (f.kind === "list" && Array.isArray(x)) out[f.key] = x.map((s) => String(s).trim()).filter(Boolean);
    else if (typeof x === "string") out[f.key] = x.trim();
  }
  return out as T;
}

/** RecordDialog: the form of one record; Save writes it with undo. */
export function RecordDialog<T, R>({
  title,
  value: initial,
  fields,
  isNew,
  onClose,
  save,
  onSaved,
  extra,
  footerStart,
  disabled,
  label,
}: {
  title: string;
  value: T;
  fields: readonly FormField<T>[];
  isNew: boolean;
  onClose: () => void;
  save: (v: T) => Promise<R>;
  onSaved: (r: R) => void;
  extra?: (v: T, set: (v: T) => void) => ReactNode;
  footerStart?: ReactNode;
  disabled?: boolean;
  label: (v: T) => string;
}) {
  const write = useWrite();
  const [v, setV] = useState<T>(initial);
  const [problems, setProblems] = useState<Record<string, string>>({});
  useEffect(() => setV(initial), [initial]);
  const lack = missing(fields, v);
  const submit = async () => {
    if (lack.length) return;
    setProblems({});
    const body = clean(fields, v);
    let failed: unknown = null;
    const r = await write({
      label: label(body),
      call: async () => {
        try {
          return await save(body);
        } catch (e) {
          failed = e;
          throw e;
        }
      },
      onDone: (res) => {
        onSaved(res);
        onClose();
      },
      onUndone: () => onSaved(undefined as never),
      reapply: async (cur) => {
        const res = await save({ ...body, version: (cur as { version?: string }).version } as T);
        onSaved(res);
        onClose();
      },
      toast: true,
    });
    if (r === undefined && failed instanceof ApiError && failed.problems.length) setProblems(problemsByPath(failed));
  };
  return (
    <Modal
      open
      onClose={onClose}
      title={title}
      width={640}
      footer={
        <>
          {footerStart}
          <span className="ui-toolbar-gap" />
          <button type="button" className="ui-btn" onClick={onClose}>
            {disabled ? "Close" : "Cancel"}
          </button>
          {!disabled && (
            <button type="button" className="ui-btn ui-btn-primary" disabled={lack.length > 0} title={lack.length ? `Fill in: ${lack.join(", ")}` : undefined} onClick={() => void submit()}>
              {isNew ? "Add" : "Save"}
            </button>
          )}
        </>
      }
    >
      <form
        onSubmit={(e) => {
          e.preventDefault();
          void submit();
        }}
        onKeyDown={(e) => {
          if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) void submit();
        }}
      >
        <FormFields fields={fields} value={v} onChange={setV} isNew={isNew} problems={problems} disabled={disabled} />
        {extra?.(v, setV)}
        <button type="submit" hidden />
      </form>
    </Modal>
  );
}

export interface ListColumn<T> {
  label: string;
  render: (v: T) => ReactNode;
  num?: boolean;
}

/** RecordTable: the records as a list; a row opens with click or Enter. */
export function RecordTable<T>({ items, columns, onOpen, rowKey, empty, emptyIcon = "file", dim }: { items: readonly T[]; columns: readonly ListColumn<T>[]; onOpen?: (v: T) => void; rowKey: (v: T) => string; empty: string; emptyIcon?: IconName; dim?: (v: T) => boolean }) {
  if (items.length === 0) return <EmptyState icon={emptyIcon} text={empty} />;
  return (
    <table className="fin-table fin-table-list">
      <thead>
        <tr>
          {columns.map((c, i) => (
            <th key={i} scope="col" className={c.num ? "fin-num" : undefined}>
              {c.label}
            </th>
          ))}
        </tr>
      </thead>
      <tbody>
        {items.map((v) => (
          <tr
            key={rowKey(v)}
            className={`${onOpen ? "fin-row-drill" : ""}${dim?.(v) ? " fin-row-dim" : ""}`}
            tabIndex={onOpen ? 0 : undefined}
            onClick={onOpen ? () => onOpen(v) : undefined}
            onKeyDown={onOpen ? (e) => e.key === "Enter" && onOpen(v) : undefined}
          >
            {columns.map((c, i) =>
              i === 0 ? (
                <th key={i} scope="row">
                  {c.render(v)}
                </th>
              ) : (
                <td key={i} className={c.num ? "fin-num" : undefined}>
                  {c.render(v)}
                </td>
              ),
            )}
          </tr>
        ))}
      </tbody>
    </table>
  );
}

export function SectionHead({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <div className="fin-toolbar">
      <h2 className="ui-h2">{title}</h2>
      <span className="ui-toolbar-gap" />
      {children}
    </div>
  );
}

export function AddButton({ label, onClick, disabled }: { label: string; onClick: () => void; disabled?: boolean }) {
  return (
    <button type="button" className="ui-btn ui-btn-small ui-btn-primary" onClick={onClick} disabled={disabled}>
      <Icon name="plus" size={14} /> {label}
    </button>
  );
}

/** SelectField: a kit Select with a label, for forms outside FormFields. */
export function SelectField({ label, options, value, onChange, disabled, onCreate }: { label: string; options: Option[]; value: string; onChange: (v: string) => void; disabled?: boolean; onCreate?: (name: string) => void }) {
  return (
    <div className="fin-field">
      <span className="fin-label">{label}</span>
      <Select options={options} value={value || null} onChange={(v) => onChange(v ?? "")} label={label} clearable disabled={disabled} onCreate={onCreate} />
    </div>
  );
}
