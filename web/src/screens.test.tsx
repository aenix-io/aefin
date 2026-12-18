// @vitest-environment jsdom
//
// Smoke tests: the whole app drawn at every screen's address with the
// invented fixtures answering the API, then axe-core (WCAG 2.2 A and AA,
// colour contrast left to the browser check) on the main screens, and the
// 10 000-line filter timed.

import axe from "axe-core";
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeAll, describe, expect, it } from "vitest";

import { App } from "./App";
import { CATEGORIES, manyTxns } from "./fixtures";
import { installFixtureFetch } from "./fixtureServer";
import { EMPTY_FILTER } from "./routes";
import { filterTxns, totals } from "./screens/txnfilter";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

beforeAll(() => {
  installFixtureFetch();
  const g = globalThis as Record<string, unknown>;
  g.ResizeObserver ??= class {
    observe() {}
    unobserve() {}
    disconnect() {}
  };
  window.matchMedia ??= ((q: string) => ({ matches: false, media: q, onchange: null, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {}, dispatchEvent: () => false })) as typeof window.matchMedia;
  Element.prototype.scrollIntoView ??= function () {};
});

let root: Root | null = null;
let host: HTMLDivElement | null = null;
afterEach(() => {
  act(() => root?.unmount());
  host?.remove();
  root = null;
  sessionStorage.clear();
});

async function open(path: string): Promise<HTMLElement> {
  window.history.replaceState(null, "", path);
  host = document.createElement("div");
  document.body.appendChild(host);
  root = createRoot(host);
  await act(async () => root?.render(<App />));
  for (let i = 0; i < 30; i++) {
    await act(async () => new Promise((r) => setTimeout(r, 10)));
    if (!host.querySelector(".ui-skeleton") && host.querySelector("h1")) break;
  }
  return host;
}

const SCREENS: [string, RegExp][] = [
  ["/", /Cash|Net burn/],
  ["/review", /Review|To review|line/i],
  ["/txns", /Transactions/],
  ["/txns/t1", /Transactions/],
  ["/txns?view=chains", /November salaries/],
  ["/txns?view=chains&chain=ch-1", /Recipients/],
  ["/txns?view=transfers", /Proposed pairs/],
  ["/invoices", /2026-0041/],
  ["/invoices/inv-1", /Support, October/],
  ["/reports/pnl", /Profit and loss/],
  ["/reports/accountant?entity=nw-sro", /Profit and loss/],
  ["/plan/b-sro-2026", /Plan/],
  ["/close", /Northwind s\.r\.o\./],
  ["/close/nw-sro/2026-11", /Checks/],
  ["/setup/entities", /Northwind Labs Inc/],
  ["/setup/accounts", /Testbanka EUR/],
  ["/setup/categories", /Categories/],
  ["/setup/dims", /Cost type/],
  ["/setup/counterparties", /CloudCo Hosting/],
  ["/setup/rules", /CloudCo is hosting/],
  ["/setup/templates", /Platform team split/],
  ["/setup/maps", /Accountant maps/],
  ["/setup/rates", /USD\/CZK/],
  ["/setup/crypto", /Lots/],
  ["/setup/contracts", /Support for Example GmbH/],
  ["/setup/recurring", /Office rent/],
  ["/setup/imports", /testbanka-2026-11\.xml/],
  ["/setup/access", /Demo Admin|demo-admin/],
];

describe("every screen draws from the fixtures", () => {
  for (const [path, want] of SCREENS) {
    it(path, async () => {
      const el = await open(path);
      expect(el.textContent).toMatch(want);
      expect(el.textContent).not.toMatch(/No fixture for|went wrong|Oops/);
    });
  }
});

describe("accessibility of the main screens", () => {
  for (const path of ["/", "/review", "/txns", "/invoices", "/reports/monthly", "/plan/b-sro-2026", "/close", "/setup/accounts"]) {
    it(path, async () => {
      await open(path);
      const r = await axe.run(document.body, { runOnly: ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"], rules: { "color-contrast": { enabled: false } } });
      const bad = r.violations.filter((v) => v.impact === "serious" || v.impact === "critical");
      expect(bad.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(" ")).slice(0, 3).join(", ")}`)).toEqual([]);
    });
  }
});

describe("performance", () => {
  it("filters and sums 10 000 lines in under 50 ms", () => {
    const all = manyTxns(10_000);
    filterTxns(all, { ...EMPTY_FILTER, q: "warm" }, "", CATEGORIES);
    const t0 = performance.now();
    const shown = filterTxns(all, { ...EMPTY_FILTER, categories: ["expenses"], q: "invoice", min: "200" }, "", CATEGORIES);
    totals(shown);
    const ms = performance.now() - t0;
    expect(shown.length).toBeGreaterThan(0);
    expect(ms).toBeLessThan(50);
  });
});
