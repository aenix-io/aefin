import { writeFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { defineConfig, type Plugin } from "vite";
import react from "@vitejs/plugin-react";

// keepDist re-creates dist/.gitkeep after every build: the Go binary embeds
// web/dist via go:embed, which needs one file present even on a fresh
// checkout that has not built the UI, and emptyOutDir would delete it.
function keepDist(): Plugin {
  return {
    name: "aefin-keep-dist",
    closeBundle() {
      writeFileSync("dist/.gitkeep", "");
    },
  };
}

const here = (p: string) => fileURLToPath(new URL(p, import.meta.url));

// The UI kit comes from aemarket, a git submodule at vendor/aemarket
// (`git submodule update --init`). @kit is its web/src/ui, @kit-src its
// web/src (errors, csv, charts). Its fonts and icons are served from its
// public folder. During `vite dev`, /api and /auth go to a local aefin.
export default defineConfig({
  base: "/",
  plugins: [react(), keepDist()],
  publicDir: here("./vendor/aemarket/web/public"),
  resolve: {
    alias: [
      { find: /^@kit$/, replacement: here("./vendor/aemarket/web/src/ui/index.ts") },
      { find: /^@kit\//, replacement: here("./vendor/aemarket/web/src/ui/") },
      { find: /^@kit-src\//, replacement: here("./vendor/aemarket/web/src/") },
    ],
    dedupe: ["react", "react-dom"],
  },
  build: {
    chunkSizeWarningLimit: 900,
    outDir: "dist",
    emptyOutDir: true,
  },
  server: {
    port: 5175,
    proxy: {
      "/api": { target: "http://127.0.0.1:8090" },
      "/auth": { target: "http://127.0.0.1:8090" },
    },
  },
});
