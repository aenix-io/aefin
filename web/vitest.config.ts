import { fileURLToPath } from "node:url";
import { defineConfig } from "vitest/config";

const here = (p: string) => fileURLToPath(new URL(p, import.meta.url));

export default defineConfig({
  resolve: {
    alias: [
      { find: /^@kit$/, replacement: here("./vendor/aemarket/web/src/ui/index.ts") },
      { find: /^@kit\//, replacement: here("./vendor/aemarket/web/src/ui/") },
      { find: /^@kit-src\//, replacement: here("./vendor/aemarket/web/src/") },
    ],
    dedupe: ["react", "react-dom"],
  },
  test: { maxWorkers: 2, include: ["src/**/*.test.{ts,tsx}"] },
});
