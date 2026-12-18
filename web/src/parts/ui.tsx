// Small pieces every aefin screen uses: the page head, a labelled field,
// the file drop zone, the load states (skeleton after 150 ms, the error
// sentence with Retry), month inputs and a confirm-by-typing reason dialog.

import { useId, useRef, useState, type DragEvent, type ReactNode } from "react";

import { ErrorState, Icon, Modal, Skeleton } from "@kit";

import { ApiError, errorText } from "../api";
import type { Load } from "../store";

export function PageHead({ title, sub, children }: { title: ReactNode; sub?: ReactNode; children?: ReactNode }) {
  return (
    <header className="fin-head">
      <div className="fin-head-text">
        <h1 className="fin-h1">{title}</h1>
        {sub && <p className="fin-sub">{sub}</p>}
      </div>
      {children && <div className="fin-head-actions">{children}</div>}
    </header>
  );
}

/** Field: a label over a control; the error under it. */
export function Field({ label, children, error, hint, wide }: { label: string; children: (id: string) => ReactNode; error?: string; hint?: string; wide?: boolean }) {
  const id = useId();
  return (
    <div className={`fin-field${wide ? " fin-field-wide" : ""}${error ? " ui-invalid-field" : ""}`}>
      <label htmlFor={id} className="fin-label">
        {label}
      </label>
      {children(id)}
      {hint && !error && <span className="fin-hint">{hint}</span>}
      {error && (
        <span className="ui-field-error" role="alert">
          {error}
        </span>
      )}
    </div>
  );
}

/** problemsByPath: a 422's field problems keyed by path. */
export function problemsByPath(e: unknown): Record<string, string> {
  const out: Record<string, string> = {};
  if (e instanceof ApiError) {
    for (const p of e.problems) {
      out[p.path] = p.detail;
    }
  }
  return out;
}

/** LoadView: the skeleton while loading, the error with Retry, then the
 *  content. */
export function LoadView<T>({ load, shape = "row", children }: { load: Load<T>; shape?: "row" | "card" | "chart" | "text"; children: (data: T) => ReactNode }) {
  if (load.data !== undefined) {
    return <>{children(load.data)}</>;
  }
  if (load.error) {
    const e = load.error;
    return <ErrorState text={errorText(e)} code={e instanceof ApiError ? e.code || String(e.status) : undefined} onRetry={() => void load.reload()} />;
  }
  return <Skeleton shape={shape} count={shape === "row" ? 10 : 3} />;
}

/** DropZone: drop files or choose them. */
export function DropZone({ accept, label, multiple, onFiles, disabled, children }: { accept?: string; label: string; multiple?: boolean; onFiles: (files: File[]) => void; disabled?: boolean; children?: ReactNode }) {
  const input = useRef<HTMLInputElement>(null);
  const [over, setOver] = useState(false);
  const drop = (e: DragEvent) => {
    e.preventDefault();
    setOver(false);
    if (disabled) return;
    const files = Array.from(e.dataTransfer.files ?? []);
    if (files.length) onFiles(multiple ? files : files.slice(0, 1));
  };
  return (
    <div
      className={`fin-drop${over ? " fin-drop-over" : ""}${disabled ? " fin-drop-off" : ""}`}
      onDragOver={(e) => {
        e.preventDefault();
        setOver(true);
      }}
      onDragLeave={() => setOver(false)}
      onDrop={drop}
    >
      <Icon name="attach" size={20} className="ui-faint" />
      <span>{label}</span>
      <button type="button" className="ui-btn ui-btn-small" disabled={disabled} onClick={() => input.current?.click()}>
        Choose a file
      </button>
      <input
        ref={input}
        type="file"
        hidden
        accept={accept}
        multiple={multiple}
        aria-label={label}
        onChange={(e) => {
          const files = Array.from(e.target.files ?? []);
          e.target.value = "";
          if (files.length) onFiles(files);
        }}
      />
      {children}
    </div>
  );
}

/** ReasonDialog: an action that needs a reason (reopen a month, an
 *  adjustment), confirmed with the reason typed in. */
export function ReasonDialog({ open, title, label, action, onClose, onSubmit, children }: { open: boolean; title: string; label: string; action: string; onClose: () => void; onSubmit: (reason: string) => Promise<void> | void; children?: ReactNode }) {
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);
  const id = useId();
  const submit = async () => {
    if (!reason.trim()) return;
    setBusy(true);
    try {
      await onSubmit(reason.trim());
      setReason("");
      onClose();
    } finally {
      setBusy(false);
    }
  };
  return (
    <Modal
      open={open}
      onClose={onClose}
      title={title}
      footer={
        <>
          <button type="button" className="ui-btn" onClick={onClose}>
            Cancel
          </button>
          <button type="button" className="ui-btn ui-btn-primary" disabled={!reason.trim() || busy} onClick={() => void submit()}>
            {action}
          </button>
        </>
      }
    >
      {children}
      <label htmlFor={id} className="fin-label">
        {label}
      </label>
      <textarea
        id={id}
        className="ui-input"
        rows={3}
        value={reason}
        autoFocus
        onChange={(e) => setReason(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
            e.preventDefault();
            void submit();
          }
        }}
      />
    </Modal>
  );
}

/** MonthInput: a month field ("2026-03"). */
export function MonthInput({ value, onChange, label, min, max }: { value: string; onChange: (m: string) => void; label: string; min?: string; max?: string }) {
  return <input type="month" className="ui-input ui-input-small fin-month" aria-label={label} value={value} min={min} max={max} onChange={(e) => onChange(e.target.value)} />;
}

/** addMonths: "2026-03" + 2 = "2026-05". */
export function addMonth(month: string, n: number): string {
  const [y, m] = month.split("-").map(Number);
  const t = y * 12 + (m - 1) + n;
  return `${Math.floor(t / 12)}-${String((t % 12) + 1).padStart(2, "0")}`;
}

/** monthsBetween: every month from a to b inclusive. */
export function monthsBetween(a: string, b: string): string[] {
  const out: string[] = [];
  let m = a;
  let guard = 0;
  while (m <= b && guard++ < 600) {
    out.push(m);
    m = addMonth(m, 1);
  }
  return out;
}

/** Toggle: a labelled checkbox. */
export function Toggle({ checked, onChange, label, disabled }: { checked: boolean; onChange: (v: boolean) => void; label: string; disabled?: boolean }) {
  return (
    <label className="fin-toggle">
      <input type="checkbox" checked={checked} disabled={disabled} onChange={(e) => onChange(e.target.checked)} />
      {label}
    </label>
  );
}
