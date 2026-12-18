// Unit tests of the pure parts: exact decimals, money formatting, the
// review queue, the split editor, plan paste, URL filters, the report
// renderer, CSV mapping preview and the category tree.

import { describe, expect, it } from "vitest";

import * as d from "./dec";
import { money, MINUS, pct } from "./fmt";
import { drillHref, EMPTY_FILTER, filterFromQuery, filterToQuery } from "./routes";
import { CATEGORIES, txn } from "./fixtures";
import { cellText, negativeCell, rowClass } from "./parts/report";
import { parseClipboard, pasteBlock, rowTotal, signFor } from "./parts/grid";
import * as sp from "./parts/split";
import { QUEUE_START, queueReducer } from "./screens/review";
import { filterTxns, totals } from "./screens/txnfilter";
import { ageing, bucketOf, dso } from "./screens/invoicelogic";
import { balanceGap, preview, readAmount, readDate } from "./screens/setup/csvpreview";
import { add as addCat, indent, move, outdent } from "./screens/setup/cattree";
import { explorerURL } from "./screens/Chains";
import { presetRange, serverId } from "./screens/Reports";
import { templateProblems } from "./screens/setup/Rules";
import { monthState, stripMonths } from "./screens/Close";
import { INVOICES } from "./fixtures";

describe("decimals", () => {
  it("adds without float error", () => {
    expect(d.add("0.1", "0.2")).toBe("0.3");
    expect(d.sum(["1000000.01", "-0.01", "0.00000001"])).toBe("1000000.00000001");
  });
  it("rounds half away from zero", () => {
    expect(d.round("2.345", 2)).toBe("2.35");
    expect(d.round("-2.345", 2)).toBe("-2.35");
  });
  it("reads amounts the way people type them", () => {
    expect(d.parseTyped("1 234,56")).toBe("1234.56");
    expect(d.parseTyped("1,234.56")).toBe("1234.56");
    expect(d.parseTyped("1,5")).toBe("1.5");
    expect(d.parseTyped("2k")).toBe("2000");
    expect(d.parseTyped("\u2212 12")).toBe("-12");
    expect(d.parseTyped("abc")).toBeNull();
  });
  it("splits shares with the remainder on the last part", () => {
    const parts = d.sharesToAmounts("100", ["0.3333", "0.3333", "0.3334"], 2);
    expect(d.sum(parts)).toBe("100");
  });
});

describe("money", () => {
  it("uses the currency's sign, places and a true minus", () => {
    expect(money("-1234.5", "USD")).toBe(`${MINUS}$1,234.50`);
    expect(money("1000", "CZK")).toContain("CZK");
    expect(pct("0.125")).toBe("13%");
  });
});

describe("review queue", () => {
  const s0 = queueReducer(QUEUE_START, { type: "load", ids: ["a", "b", "c", "d"] });
  it("moves and clamps", () => {
    expect(queueReducer(s0, { type: "move", delta: -1 }).focus).toBe(0);
    expect(queueReducer(s0, { type: "move", delta: 9 }).focus).toBe(3);
  });
  it("extends a selection with shift", () => {
    const s = queueReducer(queueReducer(s0, { type: "extend", delta: 1 }), { type: "extend", delta: 1 });
    expect(s.selected).toEqual(["a", "b", "c"]);
  });
  it("removes confirmed lines and puts them back on undo", () => {
    const r = queueReducer({ ...s0, focus: 1 }, { type: "remove", ids: ["b"] });
    expect(r.ids).toEqual(["a", "c", "d"]);
    const back = queueReducer(r, { type: "restore", items: [{ id: "b", at: 1 }] });
    expect(back.ids).toEqual(["a", "b", "c", "d"]);
  });
  it("sends a skipped line to the end and keeps it there on reload", () => {
    const s = queueReducer(s0, { type: "skip" });
    expect(s.ids.at(-1)).toBe("a");
    expect(queueReducer(s, { type: "load", ids: ["a", "b", "c", "d"] }).ids.at(-1)).toBe("a");
  });
});

describe("split editor", () => {
  const s = sp.fromSplits("-1000", "USD", [{ amount: "-1000", category: "payroll" }]);
  it("gives the remainder to the last row", () => {
    const two = sp.addRow(s);
    const r = sp.setAmount(two, 0, "400").state;
    expect(r.rows.map((x) => x.amount)).toEqual(["-400", "-600"]);
    expect(sp.balanced(r)).toBe(true);
  });
  it("turns a share into an amount", () => {
    const two = sp.addRow(s);
    const r = sp.setShare(two, 0, "25").state;
    expect(r.rows[0].amount).toBe("-250");
    expect(sp.left(r)).toBe("0");
  });
  it("shows what is left when the last row is edited", () => {
    const two = sp.addRow(s);
    const r = sp.setAmount(two, 1, "100").state;
    expect(sp.balanced(r)).toBe(false);
  });
  it("applies a template with the last share taking the remainder", () => {
    const r = sp.applyTemplate("-100", "USD", { id: "t", name: "t", parts: [{ share: "0.3333", category: "a" }, { share: "0.6667", category: "b" }] });
    expect(d.sum(r.rows.map((x) => x.amount))).toBe("-100");
  });
});

describe("plan grid", () => {
  it("parses a spreadsheet block", () => {
    expect(parseClipboard("1\t2\n3\t4\n")).toEqual([
      ["1", "2"],
      ["3", "4"],
    ]);
  });
  it("pastes a block with expense signs and reports text cells", () => {
    const r = pasteBlock({}, ["saas", "subscriptions"], ["expense", "income"], { row: 0, col: 10 }, [
      ["100", "200", "300"],
      ["x", "50"],
    ]);
    expect(r.cells.saas.slice(10)).toEqual(["-100", "-200"]);
    expect(r.cells.subscriptions[11]).toBe("50");
    expect(r.bad).toHaveLength(1);
    expect(rowTotal(r.cells.saas)).toBe("-300");
    expect(signFor("expense", "-5")).toBe("-5");
  });
});

describe("URL filters", () => {
  it("round-trips through the query", () => {
    const f = { ...EMPTY_FILTER, accounts: ["a", "b"], from: "2026-01", to: "2026-03", categories: ["saas"], dims: { person: "alex" }, q: "cloud", cashClass: "operating" };
    expect(filterFromQuery(filterToQuery(f))).toEqual(f);
  });
  it("reads a month drill-down", () => {
    const f = filterFromQuery({ month: "2026-11", category: "income" });
    expect([f.from, f.to, f.categories]).toEqual(["2026-11", "2026-11", ["income"]]);
  });
  it("maps report paths to screens", () => {
    expect(drillHref("/accounts?entity=x")).toBe("/setup/accounts?entity=x");
    expect(drillHref("category=income")).toBe("/txns?category=income");
  });
});

describe("transactions filter", () => {
  const list = Array.from({ length: 30 }, (_, i) => txn(i));
  it("filters by category with its children and by text", () => {
    const f = { ...EMPTY_FILTER, categories: ["expenses"] };
    expect(filterTxns(list, f, "", CATEGORIES).every((t) => t.splits.some((s) => ["saas", "contractors", "payroll"].includes(s.category)))).toBe(true);
    expect(filterTxns(list, { ...EMPTY_FILTER, q: "cloudco" }, "", CATEGORIES).every((t) => t.counterparty === "CloudCo Hosting")).toBe(true);
  });
  it("sums exactly in USD", () => {
    expect(totals([txn(0, { usd_amount: "0.1" }), txn(1, { usd_amount: "0.2" })]).usd).toBe("0.3");
  });
});

describe("report renderer", () => {
  it("formats cells by column kind and marks negatives", () => {
    const col = { key: "v", label: "V", kind: "money" };
    expect(cellText({ n: "-5" }, col, "EUR")).toBe(`${MINUS}€5.00`);
    expect(negativeCell({ n: "-5" }, col)).toBe(true);
    expect(cellText({ t: "Income" }, { key: "n", label: "", kind: "text" }, "USD")).toBe("Income");
    expect(rowClass({ key: "x", kind: "total", cells: {} })).toContain("fin-row-total");
  });
});

describe("CSV mapping preview", () => {
  const headers = ["Datum", "Castka", "Protistrana", "Popis"];
  const rows = [
    ["01.11.2026", "-1 200,50", "CloudCo Hosting", "Hosting"],
    ["31.11.2026", "abc", "", ""],
  ];
  it("reads Czech dates and decimal commas", () => {
    expect(readDate("05.11.2026", "DD.MM.YYYY")).toBe("2026-11-05");
    expect(readAmount("-1 200,50", ",")).toBe("-1200.5");
    expect(readAmount("(15.00)", ".")).toBe("-15");
  });
  it("marks rows that do not read", () => {
    const p = preview(headers, rows, { date: "Datum", amount: "Castka", counterparty: "Protistrana", description: "Popis", decimal: ",", date_format: "DD.MM.YYYY" }, "CZK");
    expect(p.rows[0].amount).toBe("-1200.5");
    expect(p.bad).toBe(1);
    expect(p.outflow).toBe("-1200.5");
  });
  it("adds debit and credit columns", () => {
    const p = preview(["d", "in", "out"], [["2026-11-01", "", "50"]], { date: "d", credit: "in", debit: "out" }, "EUR");
    expect(p.rows[0].amount).toBe("-50");
  });
  it("names the gap of a statement that does not add up", () => {
    expect(balanceGap("100", "50", "140")).toBe("-10");
  });
});

describe("category tree", () => {
  it("moves, indents and outdents", () => {
    const moved = move(CATEGORIES, "saas", -1);
    const sib = moved.filter((c) => c.parent === "expenses").sort((a, b) => (a.order ?? 0) - (b.order ?? 0));
    expect(sib.findIndex((c) => c.id === "saas")).toBeLessThan(sib.findIndex((c) => c.id === "infrastructure"));
    const ind = indent(CATEGORIES, "contractors");
    expect(ind.find((c) => c.id === "contractors")?.parent).toBe("payroll");
    expect(outdent(ind, "contractors").find((c) => c.id === "contractors")?.parent).toBe("expenses");
    expect(addCat(CATEGORIES, { id: "new", name: "New", parent: "income", kind: "expense" }).find((c) => c.id === "new")?.kind).toBe("income");
  });
});

describe("other screen logic", () => {
  it("ages receivables and computes days to pay", () => {
    expect(bucketOf(64)).toBe("61-90");
    const a = ageing(INVOICES);
    expect(a.find((x) => x.currency === "EUR")?.buckets["61-90"]).toBe("12000");
    expect(dso(INVOICES, "2026-12-18")).toBe(19);
  });
  it("links a hash to its explorer", () => {
    expect(explorerURL("tron", "abc")).toBe("https://tronscan.org/#/transaction/abc");
    expect(explorerURL("unknown", "abc")).toBe("");
  });
  it("picks report periods and ids", () => {
    expect(presetRange("quarter", "2026-11-18")).toEqual({ from: "2026-10", to: "2026-11" });
    expect(presetRange("last", "2026-01-05")).toEqual({ from: "2025-12", to: "2025-12" });
    expect(serverId("forecast", "12m")).toBe("forecast12m");
  });
  it("checks template shares", () => {
    expect(templateProblems({ id: "", name: "x", parts: [{ share: "0.5", category: "a" }] })).toHaveLength(1);
  });
  it("draws the close strip", () => {
    expect(stripMonths("2026-12-18")).toHaveLength(12);
    expect(monthState(undefined, "2026-12", "2026-12-18")).toBe("future");
    expect(monthState(undefined, "2026-03", "2026-12-18")).toBe("before");
  });
});

describe("fixes from the browser pass", () => {
  it("money in an entity-currency column takes the row's currency", async () => {
    const { rowCurrency } = await import("./parts/report");
    const row = { cells: { currency: { t: "CZK" } } } as never;
    expect(rowCurrency(row, { key: "local", label: "Cash, entity currency" } as never, "USD")).toBe("CZK");
    expect(rowCurrency(row, { key: "usd", label: "Cash" } as never, "USD")).toBe("USD");
    expect(rowCurrency(row, { key: "x", label: "Cash", currency: "EUR" } as never, "USD")).toBe("EUR");
  });

  it("null lists from the server become empty lists", async () => {
    const { fillLists } = await import("./api");
    const v = fillLists({ txn: { splits: null, note: null }, invoices: null, users: null }) as Record<string, unknown>;
    expect(v.invoices).toEqual([]);
    expect((v.txn as Record<string, unknown>).splits).toEqual([]);
    expect((v.txn as Record<string, unknown>).note).toBeNull();
    expect(v.users).toBeNull();
  });

  it("forecast weeks are labelled by their date", async () => {
    const { xLabel } = await import("./parts/report");
    expect(xLabel("Week 3 (2027-01-01)", [])).toMatch(/1 Jan/);
  });

  it("lines to confirm become one check", async () => {
    const { groupProblems } = await import("./screens/Close");
    const ps = [
      { kind: "unconfirmed", account: "a", txn: "t1", detail: "x", blocking: true },
      { kind: "unconfirmed", account: "b", txn: "t2", detail: "y", blocking: true },
      { kind: "no_statement", account: "w", detail: "z", blocking: true },
    ];
    const g = groupProblems(ps);
    expect(g).toHaveLength(2);
    expect(g[0].detail).toBe("2 lines of this month are not confirmed yet.");
    expect(g[0].account).toBeUndefined();
  });

  it("a plan parent row stays empty where no child has a figure", async () => {
    const { sumRows } = await import("./parts/grid");
    const cells = { a: ["1", "", ...Array(10).fill("")], b: ["2", "", ...Array(10).fill("")] };
    const r = sumRows(cells, ["a", "b"]);
    expect(r[1]).toBe("");
    expect(Number(r[0])).toBe(3);
  });
});
