// The review queue's keyboard state: which line has focus, which are
// selected, what was confirmed (so an undo can put it back where it was)
// and what was skipped. Pure; the screen dispatches keys into it.

export interface QueueState {
  ids: string[];
  focus: number;
  selected: string[];
  /** anchor: where shift-extension started. */
  anchor: number | null;
  skipped: string[];
}

export const QUEUE_START: QueueState = { ids: [], focus: 0, selected: [], anchor: null, skipped: [] };

export type QueueAction =
  | { type: "load"; ids: string[] }
  | { type: "move"; delta: number }
  | { type: "extend"; delta: number }
  | { type: "focus"; index: number }
  | { type: "toggle" }
  | { type: "selectAll" }
  | { type: "clear" }
  | { type: "remove"; ids: string[] }
  | { type: "restore"; items: { id: string; at: number }[] }
  | { type: "skip" };

const clamp = (n: number, len: number) => Math.max(0, Math.min(Math.max(0, len - 1), n));

export function queueReducer(s: QueueState, a: QueueAction): QueueState {
  switch (a.type) {
    case "load": {
      // keep the focused line focused when it is still in the list
      const cur = s.ids[s.focus];
      const skipped = s.skipped.filter((id) => a.ids.includes(id));
      // skipped lines go to the end, in the order they were skipped
      const ids = [...a.ids.filter((id) => !skipped.includes(id)), ...skipped];
      const at = cur ? ids.indexOf(cur) : -1;
      return { ids, focus: at >= 0 ? at : clamp(s.focus, ids.length), selected: s.selected.filter((id) => ids.includes(id)), anchor: null, skipped };
    }
    case "move":
      return { ...s, focus: clamp(s.focus + a.delta, s.ids.length), anchor: null };
    case "focus":
      return { ...s, focus: clamp(a.index, s.ids.length), anchor: null };
    case "extend": {
      if (!s.ids.length) return s;
      const anchor = s.anchor ?? s.focus;
      const focus = clamp(s.focus + a.delta, s.ids.length);
      const lo = Math.min(anchor, focus);
      const hi = Math.max(anchor, focus);
      const range = s.ids.slice(lo, hi + 1);
      const keep = s.anchor === null ? s.selected : s.selected.filter((id) => !rangeOf(s).includes(id));
      return { ...s, focus, anchor, selected: unique([...keep, ...range]) };
    }
    case "toggle": {
      const id = s.ids[s.focus];
      if (!id) return s;
      return { ...s, selected: s.selected.includes(id) ? s.selected.filter((x) => x !== id) : [...s.selected, id], anchor: null };
    }
    case "selectAll":
      return { ...s, selected: [...s.ids], anchor: null };
    case "clear":
      return { ...s, selected: [], anchor: null };
    case "remove": {
      const gone = new Set(a.ids);
      const before = s.ids.slice(0, s.focus).filter((id) => gone.has(id)).length;
      const focusedGone = gone.has(s.ids[s.focus]);
      const ids = s.ids.filter((id) => !gone.has(id));
      // the focus stays on the line that took the confirmed one's place
      const focus = clamp(s.focus - before - (focusedGone ? 0 : 0), ids.length);
      return { ...s, ids, focus, selected: s.selected.filter((id) => !gone.has(id)), anchor: null, skipped: s.skipped.filter((id) => !gone.has(id)) };
    }
    case "restore": {
      const ids = [...s.ids];
      for (const it of [...a.items].sort((x, y) => x.at - y.at)) {
        if (!ids.includes(it.id)) ids.splice(Math.min(it.at, ids.length), 0, it.id);
      }
      const first = a.items.length ? ids.indexOf(a.items[0].id) : s.focus;
      return { ...s, ids, focus: first >= 0 ? first : s.focus, anchor: null };
    }
    case "skip": {
      const id = s.ids[s.focus];
      if (!id) return s;
      const ids = [...s.ids.filter((x) => x !== id), id];
      const focus = s.focus >= ids.length - 1 ? 0 : s.focus;
      return { ...s, ids, focus, skipped: unique([...s.skipped.filter((x) => x !== id), id]), anchor: null };
    }
  }
}

function rangeOf(s: QueueState): string[] {
  if (s.anchor === null) return [];
  const lo = Math.min(s.anchor, s.focus);
  const hi = Math.max(s.anchor, s.focus);
  return s.ids.slice(lo, hi + 1);
}

function unique(a: string[]): string[] {
  return [...new Set(a)];
}

/** targets: what an action works on: the selection, or the focused line. */
export function targets(s: QueueState): string[] {
  if (s.selected.length) return s.ids.filter((id) => s.selected.includes(id));
  const id = s.ids[s.focus];
  return id ? [id] : [];
}

/** positions: where lines sat, for restoring them after an undo. */
export function positions(s: QueueState, ids: readonly string[]): { id: string; at: number }[] {
  return ids.map((id) => ({ id, at: s.ids.indexOf(id) })).filter((p) => p.at >= 0);
}

/** aboveConfidence: lines whose suggestion is at least min sure and have a
 *  category on every part (they can be confirmed as they are). */
export function aboveConfidence<T extends { id: string; suggestion?: { confidence: number }; splits: { category?: string }[] }>(items: readonly T[], min: number): T[] {
  return items.filter((t) => (t.suggestion?.confidence ?? 0) >= min && t.splits.length > 0 && t.splits.every((s) => !!s.category));
}
