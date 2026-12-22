// @vitest-environment jsdom
//
// The personal assistant inside aefin's shell: the Assistant button in the
// top bar with the proposals of the user's own Claude, My space in the
// sidebar, Connect your Claude, and the user's default filter of
// Transactions filling an empty query. The assistant's own API is answered
// here; the rest comes from the fixtures.

import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeAll, describe, expect, it, vi } from "vitest";

import { App } from "./App";
import { fixtureFetch, installFixtureFetch } from "./fixtureServer";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const STATUS = {
  product: "aefin",
  title: "aefin",
  admin: true,
  mcp_url: "https://fin.example/mcp",
  pending: 1,
  prompts: [{ name: "afford", title: "Can we afford it?", description: "Your Claude checks whether the company can afford a new cost." }],
  catalog: {
    sections: [{ id: "finance", label: "Finance" }],
    landings: [{ id: "/txns", label: "Transactions" }],
    screens: [{ id: "txns", label: "Transactions", filters: [{ id: "status", label: "Status shown by default", values: [{ id: "unconfirmed", label: "Unconfirmed" }] }] }],
    events: [{ id: "statement.imported", label: "A statement is imported", fields: [] }],
  },
  can_write: true,
};

const SPACE = {
  dashboards: [{ id: "cash", name: "Cash and runway", pinned: true, widgets: [] }],
  prefs: { hidden: [], pinned: ["dashboard:cash"], screens: { txns: { filters: { status: "unconfirmed" } } } },
  rules: [],
  changes: [],
};

function serve(status: object) {
  const json = (v: unknown) => new Response(JSON.stringify(v), { status: 200, headers: { "Content-Type": "application/json" } });
  vi.stubGlobal("fetch", async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(typeof input === "string" ? input : input instanceof URL ? input.href : input.url, "http://fixture.local");
    if (url.pathname === "/api/assistant/status") return json(status);
    if (url.pathname === "/api/assistant/space") return json(SPACE);
    if (url.pathname === "/api/assistant/alerts") return json({ alerts: [], unread: 0 });
    if (url.pathname === "/api/assistant/proposals")
      return json({ proposals: [{ id: "p1", kind: "dashboard", summary: "Create the dashboard “Cash and runway” with 4 widgets", reason: "You open Burn and runway every Monday.", payload: {}, status: "pending", at: "2026-12-22T09:00:00Z" }] });
    return fixtureFetch(input, init);
  });
}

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
  vi.unstubAllGlobals();
  sessionStorage.clear();
});

async function until(test: () => boolean) {
  for (let i = 0; i < 100 && !test(); i++) {
    await act(async () => new Promise((r) => setTimeout(r, 20)));
  }
}

async function open(path: string) {
  window.history.replaceState(null, "", path);
  host = document.createElement("div");
  document.body.appendChild(host);
  root = createRoot(host);
  await act(async () => root?.render(<App />));
  await until(() => !!document.querySelector(".ui-ask-button"));
}

describe("the assistant in aefin", () => {
  it("shows the Assistant button with the waiting proposal and My space with the pinned dashboard", async () => {
    serve(STATUS);
    await open("/");
    const btn = document.querySelector(".ui-topbar .ui-ask-button");
    expect(btn?.textContent).toContain("Assistant");
    expect(btn?.querySelector(".ui-ask-badge")?.textContent).toBe("1");
    await until(() => (document.querySelector(".ui-nav")?.textContent ?? "").includes("Cash and runway"));
    expect(document.querySelector(".ui-nav")?.textContent).toContain("My space");
  });

  it("lists the proposals of the user's Claude in the panel", async () => {
    serve(STATUS);
    await open("/");
    await act(async () => (document.querySelector(".ui-ask-button") as HTMLButtonElement).click());
    await until(() => !!document.querySelector(".ai-prop"));
    expect(document.querySelector(".ai-prop")?.textContent).toContain("Cash and runway");
    expect(document.querySelector(".ai-prop-reason")?.textContent).toContain("every Monday");
  });

  it("shows how to connect a Claude to aefin", async () => {
    serve(STATUS);
    await open("/my/claude");
    await until(() => !!document.querySelector(".ai-connect .ui-copy-value"));
    const values = Array.from(document.querySelectorAll(".ui-copy-value")).map((x) => x.textContent);
    expect(values).toEqual(["https://fin.example/mcp", "claude mcp add --transport http aefin https://fin.example/mcp"]);
    expect(document.querySelector(".ai-prompts")?.textContent).toContain("afford");
  });

  it("opens Transactions on the user's default status", async () => {
    serve(STATUS);
    await open("/txns");
    await until(() => window.location.search.includes("status=unconfirmed"));
    expect(new URLSearchParams(window.location.search).get("status")).toBe("unconfirmed");
  });

  it("keeps a status the link already names", async () => {
    serve(STATUS);
    await open("/txns?status=confirmed");
    await until(() => false);
    expect(new URLSearchParams(window.location.search).get("status")).toBe("confirmed");
  });
});
