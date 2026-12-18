import { StrictMode } from "react";
import { createRoot } from "react-dom/client";

import "@kit-src/base.css";
import "@kit-src/sales.css";
import "@kit/ui.css";
// After the other stylesheets, so the design tokens win.
import "@kit/tokens.css";

import { App } from "./App";

async function start() {
  // `npm run dev -- --mode fixtures` serves the invented demo data without a
  // server (VITE_FIXTURES=1 in .env.fixtures); a production build never
  // includes it.
  if (import.meta.env.VITE_FIXTURES === "1") {
    const { installFixtureFetch } = await import("./fixtureServer");
    installFixtureFetch();
  }
  const container = document.getElementById("root");
  if (!container) {
    throw new Error("missing #root element");
  }
  createRoot(container).render(
    <StrictMode>
      <App />
    </StrictMode>,
  );
}

void start();
