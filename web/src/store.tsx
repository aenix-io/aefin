// The app's shared state: who is signed in, the reference data of
// /api/meta (cached by its version), the route, the global entity, and the
// write helper that every screen uses for optimistic changes with undo,
// rollback and conflict handling.

import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";

import { Modal, useToast } from "@kit";

import { api, ApiError, errorText } from "./api";
import { buildLookup, type Lookup } from "./cats";
import { href, type Route } from "./routes";
import type { AccessInfo, Meta } from "./types";

export interface Fin {
  access: AccessInfo;
  meta: Meta;
  look: Lookup;
  route: Route;
  navigate: (to: string, opts?: { replace?: boolean }) => void;
  /** entity: the global entity ("" = all). */
  entity: string;
  setEntity: (id: string) => void;
  today: string;
  canWrite: boolean;
  canAdmin: boolean;
  reloadMeta: () => Promise<void>;
  /** tick changes after an undo or a change made elsewhere; screens that
   *  hold server lists reload on it. */
  tick: number;
  bump: () => void;
  /** offline: the last request could not reach the server. */
  offline: boolean;
  setOffline: (v: boolean) => void;
  /** reviewCount: unconfirmed lines (the Review tab's badge). */
  reviewCount: number;
  setReviewCount: (n: number) => void;
}

const Ctx = createContext<Fin | null>(null);

export function FinProvider({ value, children }: { value: Fin; children: ReactNode }) {
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

export function useFin(): Fin {
  const v = useContext(Ctx);
  if (!v) {
    throw new Error("useFin outside FinProvider");
  }
  return v;
}

/** entityCurrency: the currency of the global entity, or the group's. */
export function useEntityCurrency(): string {
  const { entity, look, meta } = useFin();
  return look.entity.get(entity)?.currency ?? meta.settings.reporting_currency ?? "USD";
}

/** todayISO: the local day. */
export function todayISO(now: Date = new Date()): string {
  const y = now.getFullYear();
  const m = String(now.getMonth() + 1).padStart(2, "0");
  const d = String(now.getDate()).padStart(2, "0");
  return `${y}-${m}-${d}`;
}

export function lookupOf(meta: Meta): Lookup {
  return buildLookup(meta);
}

// ---- meta cache ----

const META_KEY = "aefin.meta";

/** readCachedMeta: the meta of the last visit, shown at once while the
 *  current one loads; replaced when the server's version differs. */
export function readCachedMeta(): Meta | null {
  try {
    const s = window.sessionStorage.getItem(META_KEY);
    return s ? (JSON.parse(s) as Meta) : null;
  } catch {
    return null;
  }
}

export function cacheMeta(m: Meta): void {
  try {
    window.sessionStorage.setItem(META_KEY, JSON.stringify(m));
  } catch {
    // the cache is an optimisation
  }
}

// ---- loading ----

export interface Load<T> {
  data: T | undefined;
  error: unknown;
  loading: boolean;
  reload: () => Promise<T | undefined>;
  set: (fn: (d: T) => T) => void;
}

/** useLoad: one server read for a screen with its loading and error states,
 *  a reload, and a setter for optimistic changes. */
export function useLoad<T>(fn: () => Promise<T>, deps: readonly unknown[]): Load<T> {
  const [data, setData] = useState<T | undefined>(undefined);
  const [error, setError] = useState<unknown>(null);
  const [loading, setLoading] = useState(true);
  const seq = useRef(0);
  const fnRef = useRef(fn);
  fnRef.current = fn;
  const reload = useCallback(async () => {
    const n = ++seq.current;
    setLoading(true);
    try {
      const v = await fnRef.current();
      if (n === seq.current) {
        setData(v);
        setError(null);
      }
      return v;
    } catch (e) {
      if (n === seq.current) {
        setError(e);
      }
      return undefined;
    } finally {
      if (n === seq.current) {
        setLoading(false);
      }
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, deps);
  useEffect(() => {
    void reload();
  }, [reload]);
  const set = useCallback((f: (d: T) => T) => setData((d) => (d === undefined ? d : f(d))), []);
  return { data, error, loading, reload, set };
}

// ---- writes ----

export interface WriteSpec<R> {
  /** label: what the toast says after the change ("Category set"). */
  label: string;
  call: () => Promise<R>;
  /** apply: the optimistic change, before the request. */
  apply?: () => void;
  /** rollback: undoes apply when the request fails. */
  rollback?: () => void;
  onDone?: (r: R) => void;
  /** onUndone: after the server reverted the change (the undo toast or ⌘Z). */
  onUndone?: () => void;
  /** reapply: on a 409 conflict, the same change made again on the
   *  current record; offered to the person with the current record shown. */
  reapply?: (current: unknown) => Promise<unknown>;
  /** toast: false keeps the change in the ⌘Z stack without a toast. */
  toast?: boolean;
}

interface ConflictState {
  label: string;
  current: unknown;
  reapply?: (current: unknown) => Promise<unknown>;
}

const ConflictCtx = createContext<((c: ConflictState) => void) | null>(null);

/** undoTokens reverts server writes newest first. */
export async function undoTokens(tokens: readonly string[]): Promise<void> {
  for (const t of [...tokens].reverse()) {
    if (t) {
      await api.undo(t);
    }
  }
}

/** useWrite runs a write: optimistic change, the request, then the undo
 *  toast (8 s) and an entry in the session's ⌘Z stack; on failure the
 *  change rolls back and a toast says why, with Retry; on a conflict the
 *  current record is shown with "Apply my change again". */
export function useWrite() {
  const { change, toast } = useToast();
  const { bump, setOffline } = useFin();
  const showConflict = useContext(ConflictCtx);
  return useCallback(
    async function run<R>(spec: WriteSpec<R>): Promise<R | undefined> {
      spec.apply?.();
      try {
        const r = await spec.call();
        setOffline(false);
        const tokens = collectTokens(r);
        if (tokens.length) {
          change(
            spec.label,
            async () => {
              await undoTokens(tokens);
              spec.onUndone?.();
              bump();
            },
            { toast: spec.toast },
          );
        } else if (spec.toast !== false) {
          toast({ text: spec.label, ms: 3000 });
        }
        spec.onDone?.(r);
        return r;
      } catch (e) {
        spec.rollback?.();
        if (e instanceof ApiError && e.status === 0) {
          setOffline(true);
        }
        if (e instanceof ApiError && e.code === "conflict" && showConflict) {
          showConflict({ label: spec.label, current: e.current, reapply: spec.reapply });
          return undefined;
        }
        toast({
          text: `${spec.label.replace(/\.$/, "")} failed. ${errorText(e)}`,
          tone: "error",
          actions: e instanceof ApiError && e.code === "monthClosed" ? [] : [{ label: "Retry", run: () => void run(spec) }],
          ms: 10000,
        });
        return undefined;
      }
    },
    [change, toast, bump, setOffline, showConflict],
  );
}

function collectTokens(r: unknown): string[] {
  if (Array.isArray(r)) {
    return r.flatMap(collectTokens);
  }
  if (r && typeof r === "object" && "undo" in r && typeof (r as { undo: unknown }).undo === "string") {
    return [(r as { undo: string }).undo];
  }
  return [];
}

/** ConflictProvider shows the record as it is now when a write was based on
 *  an older version, and lets the person apply the change again. */
export function ConflictProvider({ children }: { children: ReactNode }) {
  const [c, setC] = useState<ConflictState | null>(null);
  const [busy, setBusy] = useState(false);
  const { toast } = useToast();
  const close = () => setC(null);
  return (
    <ConflictCtx.Provider value={setC}>
      {children}
      <Modal
        open={!!c}
        onClose={close}
        title="This record changed"
        footer={
          <>
            <button type="button" className="ui-btn" onClick={close}>
              Keep the current one
            </button>
            {c?.reapply && (
              <button
                type="button"
                className="ui-btn ui-btn-primary"
                disabled={busy}
                onClick={async () => {
                  if (!c?.reapply) return;
                  setBusy(true);
                  try {
                    await c.reapply(c.current);
                    toast({ text: `${c.label.replace(/\.$/, "")}: applied again.`, ms: 3000 });
                    close();
                  } catch (e) {
                    toast({ text: errorText(e), tone: "error" });
                  } finally {
                    setBusy(false);
                  }
                }}
              >
                Apply my change again
              </button>
            )}
          </>
        }
      >
        <p>Someone changed it while you were editing, so your change was not saved. This is how it looks now.</p>
        {c && <RecordView value={c.current} />}
      </Modal>
    </ConflictCtx.Provider>
  );
}

/** RecordView: a record as label and value rows (the conflict dialog). */
export function RecordView({ value }: { value: unknown }) {
  if (!value || typeof value !== "object") {
    return null;
  }
  const rows = Object.entries(value as Record<string, unknown>).filter(([k, v]) => k !== "version" && k !== "raw" && v !== "" && v !== null && v !== undefined && !(Array.isArray(v) && v.length === 0));
  return (
    <dl className="fin-record-view">
      {rows.map(([k, v]) => (
        <div key={k}>
          <dt>{k.replace(/_/g, " ")}</dt>
          <dd>{typeof v === "object" ? JSON.stringify(v) : String(v)}</dd>
        </div>
      ))}
    </dl>
  );
}

/** useHref: a link that keeps the global entity. */
export function useEntityHref() {
  const { entity } = useFin();
  return useCallback((path: string, q: Record<string, string | undefined> = {}) => href(path, { entity: entity || undefined, ...q }), [entity]);
}

/** useMemoLookup builds the lookup when meta changes. */
export function useLookup(meta: Meta | null): Lookup | null {
  return useMemo(() => (meta ? buildLookup(meta) : null), [meta]);
}
