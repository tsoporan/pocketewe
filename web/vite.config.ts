import { execFileSync } from "node:child_process";
import { svelte } from "@sveltejs/vite-plugin-svelte";
import { type Plugin, defineConfig } from "vite";

// Settings → About shows the commit the bundle was built from; the binary embeds the same bundle.
function version(): string {
  try {
    return execFileSync("git", ["describe", "--always", "--dirty"], { encoding: "utf8" }).trim();
  } catch {
    return "unknown";
  }
}

// The service worker is a classic script: one import in it and the browser
// refuses the whole file, and notifications stop. A module it shares with the
// app does that, so the build fails instead.
const oneFileWorker: Plugin = {
  name: "one-file-worker",
  generateBundle(_, bundle) {
    const sw = bundle["sw.js"];
    if (sw?.type === "chunk" && sw.imports.length) this.error(`sw.js imports ${sw.imports.join(", ")}; it can't share a module with the app`);
  },
};

export default defineConfig({
  plugins: [svelte(), oneFileWorker],
  define: {
    __APP_VERSION__: JSON.stringify(version()),
  },
  build: {
    outDir: "dist",
    emptyOutDir: true,
    // The CSP is default-src 'self', so no asset may become a data: URI.
    assetsInlineLimit: 0,
    rolldownOptions: {
      input: { index: "index.html", sw: "src/sw.ts" },
      output: {
        // The service worker keeps one URL, /sw.js, so the browser can check it for updates.
        // It shares no module with the app, so it is a single file with no imports.
        entryFileNames: (chunk) => (chunk.name === "sw" ? "sw.js" : "assets/[name]-[hash].js"),
      },
    },
  },
  server: {
    proxy: {
      // The browser's Origin passes through unchanged; `just dev` allows
      // vite's own origin with --dev-origin, so other pages stay refused.
      "/ws": {
        target: "ws://127.0.0.1:8390",
        ws: true,
      },
      // Image uploads (POST /api/upload) check the same Origin.
      "/api": "http://127.0.0.1:8390",
    },
  },
});
