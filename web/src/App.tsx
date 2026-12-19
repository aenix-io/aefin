// aefin's shell: the kit's AppShell with the Finance section and its tabs,
// the sibling products of the shared sidebar, the global entity switcher,
// the account menu, the command palette's record search, and the router
// (the URL is the state).

import { Component, useCallback, useEffect, useMemo, useRef, useState, type ErrorInfo, type ReactNode } from "react";

import { AccountMenu, AppProviders, AppShell, ErrorState, Icon, Menu, Skeleton, useCommands, useLeaveGuard, useRemoteRecords, useScreenPrefs, type Command, type IconName, type MenuItem, type ShellSection, type ThemeChoice } from "@kit";
import { applyAppearance, persistAppearance, readAppearance } from "@kit-src/theme";
import { showTechnical } from "@kit-src/errors";

import { api, ApiError, currentFetch, errorText } from "./api";
import { buildLookup } from "./cats";
import { day, money } from "./fmt";
import { href, parseRoute, routeHref, type Route } from "./routes";
import { cacheMeta, ConflictProvider, FinProvider, readCachedMeta, todayISO, useFin, type Fin } from "./store";
import type { AccessInfo, AccessLink, Meta } from "./types";
import { Home } from "./screens/Home";
import { Review } from "./screens/Review";
import { Transactions } from "./screens/Transactions";
import { Invoices } from "./screens/Invoices";
import { Reports } from "./screens/Reports";
import { Plan } from "./screens/Plan";
import { CloseScreen } from "./screens/Close";
import { Setup } from "./screens/Setup";
import "./app.css";

export const TABS: { id: Route["tab"]; label: string; path: string; chord: string }[] = [
  { id: "home", label: "Home", path: "/", chord: "h" },
  { id: "review", label: "Review", path: "/review", chord: "r" },
  { id: "txns", label: "Transactions", path: "/txns", chord: "t" },
  { id: "invoices", label: "Invoices", path: "/invoices", chord: "i" },
  { id: "reports", label: "Reports", path: "/reports/monthly", chord: "a" },
  { id: "plan", label: "Plan", path: "/plan", chord: "p" },
  { id: "close", label: "Close", path: "/close", chord: "c" },
  { id: "setup", label: "Setup", path: "/setup/entities", chord: "s" },
];

const LINK_ICONS: Record<string, IconName> = { dream100: "star", d100: "star", crm: "deal", sales: "deal", forms: "form", mail: "mail", campaigns: "send", content: "text", market: "pipeline" };

function linkIcon(l: AccessLink): IconName {
  return (l.icon as IconName) || LINK_ICONS[l.id] || "globe";
}

/** useSiblings: the sibling products the visitor can open; each link's
 *  access URL must answer 200 with a role. */
export function useSiblings(links: readonly AccessLink[]): AccessLink[] {
  const [ok, setOk] = useState<AccessLink[]>([]);
  const sig = links.map((l) => l.id + l.url + (l.access ?? "")).join("|");
  useEffect(() => {
    let alive = true;
    void Promise.all(
      links.map(async (l) => {
        if (!l.access) return null;
        try {
          const r = await currentFetch()(l.access, { credentials: "include" });
          if (!r.ok) return null;
          const j = (await r.json()) as { role?: string };
          return j && typeof j.role === "string" && j.role ? l : null;
        } catch {
          return null;
        }
      }),
    ).then((list) => alive && setOk(list.filter((x): x is AccessLink => !!x)));
    return () => {
      alive = false;
    };
  }, [sig]);
  return ok;
}

function readLocation(): Route {
  return parseRoute(window.location.pathname, window.location.search);
}

export function App() {
  return (
    <AppProviders>
      <Root />
    </AppProviders>
  );
}

function Root() {
  const [access, setAccess] = useState<AccessInfo | null>(null);
  const [meta, setMeta] = useState<Meta | null>(() => readCachedMeta());
  const [error, setError] = useState<unknown>(null);
  const [route, setRoute] = useState<Route>(readLocation);
  const [tick, setTick] = useState(0);
  const [offline, setOffline] = useState(typeof navigator !== "undefined" && navigator.onLine === false);
  const [reviewCount, setReviewCount] = useState(0);
  const guard = useLeaveGuard();

  const load = useCallback(async () => {
    try {
      const [a, m] = await Promise.all([api.access(), api.meta()]);
      showTechnical(a.can_admin);
      setAccess(a);
      setMeta((old) => (old && old.version === m.version ? old : m));
      cacheMeta(m);
      setError(null);
    } catch (e) {
      setError(e);
    }
  }, []);
  useEffect(() => {
    void load();
  }, [load]);

  const reloadMeta = useCallback(async () => {
    const m = await api.meta();
    setMeta((old) => (old && old.version === m.version ? old : m));
    cacheMeta(m);
  }, []);

  // a change made in another tab or by Claude shows when the window is back
  useEffect(() => {
    const on = () => {
      if (document.visibilityState === "visible") void reloadMeta().catch(() => undefined);
    };
    document.addEventListener("visibilitychange", on);
    const up = () => setOffline(false);
    const down = () => setOffline(true);
    window.addEventListener("online", up);
    window.addEventListener("offline", down);
    return () => {
      document.removeEventListener("visibilitychange", on);
      window.removeEventListener("online", up);
      window.removeEventListener("offline", down);
    };
  }, [reloadMeta]);

  useEffect(() => {
    const on = () => setRoute(readLocation());
    window.addEventListener("popstate", on);
    return () => window.removeEventListener("popstate", on);
  }, []);

  const navigate = useCallback(
    async (to: string, opts: { replace?: boolean } = {}) => {
      if (/^https?:\/\//.test(to)) {
        window.location.assign(to);
        return;
      }
      const cur = window.location.pathname + window.location.search;
      if (to === cur) return;
      const samePage = to.split("?")[0] === window.location.pathname;
      if (!samePage && guard.dirty() && !(await guard.confirmLeave())) return;
      if (opts.replace) window.history.replaceState(null, "", to);
      else window.history.pushState(null, "", to);
      setRoute(readLocation());
    },
    [guard],
  );

  // The user's default filters of Transactions (set in My settings or by
  // the assistant) fill an empty query once per visit of the list.
  const txnsPrefs = useScreenPrefs("txns");
  const defaultsFor = useRef("");
  useEffect(() => {
    const at = window.location.pathname;
    const onList = route.tab === "txns" && !route.id;
    if (!onList || defaultsFor.current === at) {
      if (!onList) defaultsFor.current = "";
      return;
    }
    if (!txnsPrefs.loaded) return;
    defaultsFor.current = at;
    const extra: Record<string, string> = {};
    for (const [k, v] of Object.entries(txnsPrefs.filters)) {
      if (v && !(k in route.query)) extra[k] = v;
    }
    if (Object.keys(extra).length > 0) void navigate(routeHref({ ...route, query: { ...route.query, ...extra } }), { replace: true });
  }, [route, txnsPrefs, navigate]);

  const entity = route.query.entity ?? "";
  const setEntity = useCallback(
    (id: string) => {
      const q = { ...route.query, entity: id || undefined };
      void navigate(routeHref({ ...route, query: q as Record<string, string> }), { replace: false });
    },
    [route, navigate],
  );

  const look = useMemo(() => (meta ? buildLookup(meta) : null), [meta]);
  const fin: Fin | null =
    access && meta && look
      ? {
          access,
          meta,
          look,
          route,
          navigate: (to, o) => void navigate(to, o),
          entity: look.entity.has(entity) ? entity : "",
          setEntity,
          today: todayISO(),
          canWrite: access.can_write,
          canAdmin: access.can_admin,
          reloadMeta,
          tick,
          bump: () => setTick((t) => t + 1),
          offline,
          setOffline,
          reviewCount,
          setReviewCount,
        }
      : null;

  if (!fin) {
    if (error) {
      const notSigned = error instanceof ApiError && error.status === 401;
      return (
        <div className="fin-boot">
          {notSigned ? (
            <div className="ui-empty">
              <Icon name="lock" size={32} className="ui-empty-icon" />
              <p>You are signed out. Sign in to open the finances.</p>
              <div className="ui-empty-actions">
                <a className="ui-btn ui-btn-primary" href={`/auth/login?next=${encodeURIComponent(window.location.pathname + window.location.search)}`}>
                  Sign in
                </a>
              </div>
            </div>
          ) : (
            <ErrorState text={errorText(error)} code={error instanceof ApiError ? error.code : undefined} onRetry={() => void load()} />
          )}
        </div>
      );
    }
    return (
      <div className="fin-boot" aria-busy="true">
        <Skeleton shape="card" count={4} />
      </div>
    );
  }
  return (
    <FinProvider value={fin}>
      <ConflictProvider>
        <Shell />
      </ConflictProvider>
    </FinProvider>
  );
}

function Shell() {
  const fin = useFin();
  const { access, route, navigate, entity, look, meta } = fin;
  const siblings = useSiblings(access.links);
  const [theme, setTheme] = useState<ThemeChoice>(() => {
    try {
      return readAppearance(window.localStorage).mode;
    } catch {
      return "system";
    }
  });
  useEffect(() => {
    const mq = window.matchMedia?.("(prefers-color-scheme: dark)");
    const apply = () => {
      const a = { ...readAppearance(window.localStorage), mode: theme };
      persistAppearance(window.localStorage, a);
      applyAppearance(document.documentElement, a, !!mq?.matches);
    };
    apply();
    mq?.addEventListener?.("change", apply);
    return () => mq?.removeEventListener?.("change", apply);
  }, [theme]);

  // the Review badge: unconfirmed lines of the visible entities
  useEffect(() => {
    let alive = true;
    api
      .review(entity || undefined)
      .then((q) => alive && fin.setReviewCount(q.counts.reduce((a, c) => a + c.count, 0)))
      .catch(() => undefined);
    return () => {
      alive = false;
    };
  }, [entity, fin.tick]);

  const keep = (path: string) => href(path, { entity: entity || undefined });
  const sections: ShellSection[] = [
    {
      id: "finance",
      label: "Finance",
      icon: "money",
      href: keep("/"),
      chord: "f",
      tabs: TABS.map((t) => ({ id: t.id, label: t.label, href: keep(t.path), chord: t.chord, badge: t.id === "review" && fin.reviewCount ? fin.reviewCount : undefined })),
    },
    ...siblings.map((l) => ({ id: `link:${l.id}`, label: l.label, icon: linkIcon(l), href: l.url, tabs: [] })),
  ];

  useRemoteRecords({
    search: async (q, _kinds, signal) => {
      if (q.trim().length < 2) return [];
      const r = await api.search(q.trim(), signal);
      const cmds: Command[] = [
        ...r.txns.map((t) => ({
          id: `txn:${t.id}`,
          label: t.counterparty || t.description || t.id,
          detail: `Transaction · ${day(t.date)} · ${money(t.amount, t.currency)} · ${look.accountName(t.account)}`,
          icon: "money" as IconName,
          found: true,
          run: () => navigate(href(`/txns/${encodeURIComponent(t.id)}`, { entity: entity || undefined })),
        })),
        ...r.counterparties.map((c) => ({
          id: `cp:${c.id}`,
          label: c.name,
          detail: "Counterparty",
          icon: "company" as IconName,
          found: true,
          run: () => navigate(href("/setup/counterparties", { open: c.id })),
          actions: () => [{ id: `cp-txns:${c.id}`, label: `Transactions of ${c.name}`, run: () => navigate(href("/txns", { counterparty: c.id, entity: entity || undefined })) }],
        })),
        ...r.invoices.map((i) => ({
          id: `inv:${i.id}`,
          label: `${i.number} · ${look.counterparty.get(i.counterparty)?.name ?? i.counterparty}`,
          detail: `Invoice ${i.direction} · ${money(i.total, i.currency)} · due ${day(i.due_date)}`,
          icon: "file" as IconName,
          found: true,
          run: () => navigate(href(`/invoices/${encodeURIComponent(i.id)}`, { entity: entity || undefined })),
        })),
      ];
      return cmds;
    },
    revive: () => null,
  });

  useCommands(() => [
    { id: "entity:all", label: "Show all entities", kind: "setting", run: () => fin.setEntity("") },
    ...meta.entities.filter((e) => !e.archived).map((e) => ({ id: `entity:${e.id}`, label: `Show ${e.name} only`, kind: "setting" as const, keywords: [e.id, e.currency], run: () => fin.setEntity(e.id) })),
    ...["entities", "accounts", "categories", "dims", "counterparties", "rules", "templates", "maps", "rates", "crypto", "contracts", "recurring", "imports", "access"].map((s) => ({
      id: `nav:setup:${s}`,
      label: `Setup › ${SETUP_LABEL[s]}`,
      kind: "nav" as const,
      icon: "settings" as IconName,
      run: () => navigate(keep(`/setup/${s}`)),
    })),
    ...REPORT_NAV.map(([id, label]) => ({ id: `nav:report:${id}`, label: `Reports › ${label}`, kind: "nav" as const, icon: "chart" as IconName, run: () => navigate(keep(`/reports/${id}`)) })),
    { id: "nav:chains", label: "Transactions › Chains", kind: "nav", icon: "branch", run: () => navigate(href("/txns", { view: "chains", entity: entity || undefined })) },
    { id: "nav:transfers", label: "Transactions › Transfers and intercompany", kind: "nav", icon: "split", run: () => navigate(href("/txns", { view: "transfers", entity: entity || undefined })) },
    { id: "upload:statement", label: "Upload a statement", icon: "attach", run: () => navigate(keep("/setup/imports")) },
  ]);

  const activeTab = route.tab;
  const tabLabel = TABS.find((t) => t.id === activeTab)?.label ?? "Finance";

  return (
    <AppShell
      brand={<span className="fin-brand">aefin</span>}
      appName="aefin"
      sections={sections}
      activeSection="finance"
      activeTab={activeTab}
      navigate={(to) => navigate(to)}
      pageTitle={tabLabel}
      routeKey={`${route.tab}/${route.id ?? ""}/${route.month ?? ""}`}
      bell={<EntitySwitcher />}
      account={
        <AccountMenu
          login={access.name || access.login}
          theme={theme}
          onTheme={setTheme}
          signOut={() => {
            void api.logout().finally(() => window.location.assign("/"));
          }}
        />
      }
      banner={fin.offline ? <div className="fin-offline" role="status">Not connected. Check the connection; changes you make now will fail until it is back.</div> : undefined}
      mainId="fin-main"
    >
      <ScreenBoundary key={`${route.tab}/${route.id ?? ""}`}>
        <Screen route={route} />
      </ScreenBoundary>
    </AppShell>
  );
}

export const SETUP_LABEL: Record<string, string> = {
  entities: "Entities",
  accounts: "Accounts",
  categories: "Categories",
  dims: "Dimensions",
  counterparties: "Counterparties",
  rules: "Rules",
  templates: "Templates",
  maps: "Account maps",
  rates: "Rates",
  crypto: "Crypto",
  contracts: "Contracts",
  recurring: "Recurring",
  imports: "Imports",
  access: "Access",
};

export const REPORT_NAV: [string, string][] = [
  ["monthly", "Monthly pack"],
  ["planfact", "Plan and fact"],
  ["pnl", "P&L"],
  ["cashflow", "Cash flow"],
  ["forecast", "Forecast"],
  ["runway", "Runway"],
  ["people", "People"],
  ["customers", "Customers"],
  ["investor", "Investors"],
  ["intercompany", "Intercompany"],
  ["accountant", "Accountant export"],
];

/** ScreenBoundary: a screen that fails while drawing shows the error with
 *  Retry instead of a blank page; the shell stays usable. */
class ScreenBoundary extends Component<{ children: ReactNode }, { error: Error | null }> {
  state = { error: null as Error | null };
  static getDerivedStateFromError(error: Error) {
    return { error };
  }
  componentDidCatch(error: Error, info: ErrorInfo) {
    console.error(error, info.componentStack);
  }
  render() {
    if (this.state.error) {
      return (
        <div className="fin-page">
          <ErrorState text="This screen stopped on an error. Retry, and if it happens again, send the details to the person who runs aefin." details={this.state.error.message} onRetry={() => this.setState({ error: null })} />
        </div>
      );
    }
    return this.props.children;
  }
}

function Screen({ route }: { route: Route }): ReactNode {
  const fin = useFin();
  if (route.unknown) {
    return (
      <div className="fin-page">
        <ErrorState text="There is no such page. Check the link or go to Home." back={{ label: "Go to Home", href: "/", onClick: (e) => { e.preventDefault(); fin.navigate("/"); } }} />
      </div>
    );
  }
  switch (route.tab) {
    case "home":
      return <Home />;
    case "review":
      return <Review />;
    case "txns":
      return <Transactions />;
    case "invoices":
      return <Invoices />;
    case "reports":
      return <Reports />;
    case "plan":
      return <Plan />;
    case "close":
      return <CloseScreen />;
    case "setup":
      return <Setup />;
  }
}

/** EntitySwitcher: All or one entity, kept in the URL as entity. */
function EntitySwitcher() {
  const { meta, entity, setEntity, look } = useFin();
  const ref = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false);
  const items: MenuItem[] = [
    { id: "all", label: "All entities", checked: !entity, run: () => setEntity("") },
    ...meta.entities.filter((e) => !e.archived).map((e) => ({ id: e.id, label: e.name, hint: e.currency, checked: entity === e.id, run: () => setEntity(e.id) })),
  ];
  return (
    <>
      <button ref={ref} type="button" className="ui-btn ui-btn-small fin-entity-btn" aria-haspopup="menu" aria-expanded={open} aria-label={`Entity: ${look.entityName(entity)}`} onClick={() => setOpen((o) => !o)}>
        <Icon name="company" size={14} />
        <span className="fin-entity-name">{entity ? look.entityName(entity) : "All entities"}</span>
        <Icon name="chevron-down" size={12} />
      </button>
      <Menu open={open} onClose={() => setOpen(false)} anchor={ref} items={items} label="Entity" align="end" />
    </>
  );
}
