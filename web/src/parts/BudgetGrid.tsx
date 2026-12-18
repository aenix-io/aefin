// BudgetGrid: categories × 12 months edited like a spreadsheet: arrows
// move, typing replaces the cell, Enter commits and moves down, Esc
// cancels, Delete clears, and a block pasted from a spreadsheet fills the
// cells from the focused one. Parent rows and the totals add up the leaves;
// "fact beside plan" shows what was spent under each plan figure. The kit
// has no grid editor yet: candidate for the kit.

import { useEffect, useMemo, useRef, useState, type ClipboardEvent, type KeyboardEvent } from "react";

import * as d from "../dec";
import { formatDecimal, monthName, negative } from "../fmt";
import type { TreeNode } from "../cats";
import { colTotal, parseClipboard, pasteBlock, rowTotal, signFor, sumRows, type Cells } from "./grid";
import { descendants } from "../cats";
import type { Category } from "../types";

export interface BudgetGridProps {
  year: number;
  months: string[];
  nodes: TreeNode[];
  categories: Category[];
  cells: Cells;
  fact?: Cells | null;
  readOnly?: boolean;
  /** onChange: new cells with a label for the undo toast. */
  onChange: (cells: Cells, label: string) => void;
  /** onBad: cells of a paste that were not numbers. */
  onBad?: (bad: string[]) => void;
}

const fmt = (v: string | undefined) => (v === undefined || v === "" ? "" : formatDecimal(v, 0));

export function BudgetGrid({ months, nodes, categories, cells, fact, readOnly, onChange, onBad }: BudgetGridProps) {
  const [pos, setPos] = useState({ row: 0, col: 0 });
  const [edit, setEdit] = useState<string | null>(null);
  const box = useRef<HTMLTableElement>(null);
  const input = useRef<HTMLInputElement>(null);
  const leaves = useMemo(() => nodes.filter((n) => n.leaf).map((n) => n.cat.id), [nodes]);
  const leafKinds = useMemo(() => nodes.filter((n) => n.leaf).map((n) => n.cat.kind), [nodes]);
  const under = useMemo(() => {
    const m = new Map<string, string[]>();
    for (const n of nodes) {
      if (!n.leaf) {
        const ids = descendants(categories, n.cat.id);
        m.set(
          n.cat.id,
          leaves.filter((l) => ids.has(l)),
        );
      }
    }
    return m;
  }, [nodes, categories, leaves]);
  const rowCells = (n: TreeNode, src: Cells) => (n.leaf ? (src[n.cat.id] ?? Array(12).fill("")) : sumRows(src, under.get(n.cat.id) ?? []));
  const node = nodes[pos.row];
  const editable = !readOnly && !!node?.leaf && pos.col < 12;

  useEffect(() => {
    if (edit !== null) {
      input.current?.focus();
      input.current?.select();
    }
  }, [edit !== null]);

  const move = (dr: number, dc: number) => {
    setPos((p) => ({ row: Math.max(0, Math.min(nodes.length - 1, p.row + dr)), col: Math.max(0, Math.min(12, p.col + dc)) }));
  };
  const commit = (text: string, then: "down" | "right" | "stay" = "down") => {
    const n = nodes[pos.row];
    if (!n?.leaf) return;
    const row = [...(cells[n.cat.id] ?? Array(12).fill(""))];
    if (text.trim() === "") {
      row[pos.col] = "";
    } else {
      const v = d.parseTyped(text);
      if (v === null) {
        onBad?.([`${n.cat.name}, ${monthName(months[pos.col], "short")}: ${text}`]);
        setEdit(null);
        return;
      }
      row[pos.col] = signFor(n.cat.kind, v);
    }
    setEdit(null);
    if ((cells[n.cat.id]?.[pos.col] ?? "") !== row[pos.col]) {
      onChange({ ...cells, [n.cat.id]: row }, `${n.cat.name}, ${monthName(months[pos.col], "short")} changed`);
    }
    if (then === "down") move(1, 0);
    if (then === "right") move(0, 1);
    box.current?.focus();
  };

  const onKey = (e: KeyboardEvent<HTMLDivElement>) => {
    if (edit !== null) return;
    const k = e.key;
    if (k === "ArrowDown") move(1, 0);
    else if (k === "ArrowUp") move(-1, 0);
    else if (k === "ArrowLeft") move(0, -1);
    else if (k === "ArrowRight" || k === "Tab") {
      if (k === "Tab" && e.shiftKey) move(0, -1);
      else move(0, 1);
    } else if (k === "Enter" && editable) setEdit(cells[node.cat.id]?.[pos.col] ?? "");
    else if ((k === "Delete" || k === "Backspace") && editable) {
      const row = [...(cells[node.cat.id] ?? Array(12).fill(""))];
      if (row[pos.col] !== "") {
        row[pos.col] = "";
        onChange({ ...cells, [node.cat.id]: row }, `${node.cat.name}, ${monthName(months[pos.col], "short")} cleared`);
      }
    } else if (k.length === 1 && !e.metaKey && !e.ctrlKey && !e.altKey && /[\d.,\-−kK]/.test(k) && editable) setEdit(k);
    else return;
    e.preventDefault();
    e.stopPropagation();
  };

  const onPaste = (e: ClipboardEvent<HTMLDivElement>) => {
    if (readOnly || edit !== null) return;
    const text = e.clipboardData.getData("text/plain");
    if (!text) return;
    e.preventDefault();
    const block = parseClipboard(text);
    // the block starts at the focused leaf; parent rows are skipped
    const leafRow = node?.leaf ? leaves.indexOf(node.cat.id) : leaves.findIndex((l) => nodes.findIndex((n) => n.cat.id === l) > pos.row);
    if (leafRow < 0 || pos.col >= 12) return;
    const r = pasteBlock(cells, leaves, leafKinds, { row: leafRow, col: pos.col }, block);
    if (r.bad.length) onBad?.(r.bad.map((b) => b.replace(/^(\S+)/, (id) => categories.find((c) => c.id === id)?.name ?? id)));
    if (r.changed) onChange(r.cells, `${r.changed} cells pasted`);
  };

  const leafTotal = (src: Cells, col: number) => colTotal(src, leaves, col);
  const cellId = (r: number, c: number) => `fin-bg-${r}-${c}`;

  return (
    <div className="fin-grid-wrap">
      <table
        ref={box}
        className="fin-table fin-grid"
        role="grid"
        tabIndex={0}
        aria-label="Plan by category and month"
        aria-readonly={readOnly || undefined}
        aria-activedescendant={cellId(pos.row, pos.col)}
        onKeyDown={onKey}
        onPaste={onPaste}
      >
        <thead>
          <tr role="row">
            <th scope="col" className="fin-sticky">
              Category
            </th>
            {months.map((m) => (
              <th key={m} scope="col" className="fin-num">
                {monthName(m, "tiny")}
              </th>
            ))}
            <th scope="col" className="fin-num">
              Year
            </th>
          </tr>
        </thead>
        <tbody>
          {nodes.map((n, r) => {
            const plan = rowCells(n, cells);
            const actual = fact ? rowCells(n, fact) : null;
            return (
              <tr key={n.cat.id} role="row" className={n.leaf ? "" : "fin-row-subtotal"}>
                <th scope="row" className="fin-sticky" style={{ paddingLeft: 8 + n.depth * 16 }}>
                  {n.cat.name}
                </th>
                {[...plan, rowTotal(plan)].map((v, c) => {
                  const on = r === pos.row && c === pos.col;
                  const f = actual ? (c < 12 ? actual[c] : rowTotal(actual)) : null;
                  return (
                    <td
                      key={c}
                      id={cellId(r, c)}
                      role="gridcell"
                      aria-selected={on}
                      className={`fin-num ui-tnum fin-gcell${on ? " fin-gcell-on" : ""}${negative(v) ? " fin-neg" : ""}${c === 12 ? " fin-gtotal" : ""}`}
                      onMouseDown={() => setPos({ row: r, col: c })}
                      onDoubleClick={() => n.leaf && c < 12 && !readOnly && setEdit(cells[n.cat.id]?.[c] ?? "")}
                    >
                      {on && edit !== null ? (
                        <input
                          ref={input}
                          className="fin-gedit"
                          aria-label={`${n.cat.name}, ${monthName(months[c])}`}
                          value={edit}
                          onChange={(e) => setEdit(e.target.value)}
                          onBlur={() => edit !== null && commit(edit, "stay")}
                          onKeyDown={(e) => {
                            e.stopPropagation();
                            if (e.key === "Enter") {
                              e.preventDefault();
                              commit(edit, "down");
                            } else if (e.key === "Tab") {
                              e.preventDefault();
                              commit(edit, "right");
                            } else if (e.key === "Escape") {
                              e.preventDefault();
                              setEdit(null);
                              box.current?.focus();
                            }
                          }}
                        />
                      ) : (
                        <>
                          <span>{fmt(v)}</span>
                          {f !== null && <span className={`fin-fact${negative(f) ? " fin-neg" : ""}`}>{fmt(f) || "0"}</span>}
                        </>
                      )}
                    </td>
                  );
                })}
              </tr>
            );
          })}
        </tbody>
        <tfoot>
          <tr className="fin-row-total">
            <th scope="row" className="fin-sticky">
              Total
            </th>
            {months.map((m, c) => {
              const t = leafTotal(cells, c);
              return (
                <td key={m} className={`fin-num ui-tnum${negative(t) ? " fin-neg" : ""}`}>
                  {fmt(t)}
                  {fact && <span className="fin-fact">{fmt(leafTotal(fact, c))}</span>}
                </td>
              );
            })}
            <td className="fin-num ui-tnum fin-gtotal">
              {fmt(d.sum(months.map((_, c) => leafTotal(cells, c))))}
              {fact && <span className="fin-fact">{fmt(d.sum(months.map((_, c) => leafTotal(fact, c))))}</span>}
            </td>
          </tr>
        </tfoot>
      </table>
    </div>
  );
}
