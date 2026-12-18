// The app shell the service worker keeps on the phone, so a cold start
// doesn't wait for the tailnet: the page (index.html, stored under "/") and
// the hashed files it loads. Imported by sw.ts only: the worker can't share
// a module with the app (see vite.config.ts).

/** The cache's name. A new name starts the shell over. */
export const SHELL_CACHE = "shell-v1";

/** The key the page is stored under: the server serves index.html at "/". */
export const PAGE_KEY = "/";

/** What the worker does with a request: the page, a hashed asset, or nothing (the network as usual). */
export type FetchRole = "page" | "asset" | null;

export function fetchRole(req: { method: string; mode: string; url: string }, origin: string): FetchRole {
  if (req.method !== "GET") return null;
  const url = new URL(req.url);
  if (url.origin !== origin) return null;
  // Vite names these by their content hash: one URL never changes.
  if (url.pathname.startsWith("/assets/")) return "asset";
  // Every extensionless path is the app (the server's spa handler), but
  // /api/ and /ws are not pages.
  if (req.mode !== "navigate" || url.pathname.startsWith("/api/") || url.pathname === "/ws") return null;
  return /\.[^/]*$/.test(url.pathname) ? null : "page";
}

/** The hashed files a page loads directly: its script and stylesheet. Fonts come through the CSS and are kept as they load. */
export function shellAssets(html: string): string[] {
  const out = new Set<string>();
  for (const m of html.matchAll(/\b(?:src|href)="(\/assets\/[^"]+)"/g)) out.add(m[1]);
  return [...out];
}

/** Whether a fetched page is the app (and not, say, an error page): it loads its assets. */
export function isShell(html: string): boolean {
  return shellAssets(html).some((a) => a.endsWith(".js"));
}

/** The kept scripts and stylesheets the new page doesn't load: an old build's. Fonts stay; they rarely change. */
export function staleAssets(kept: string[], html: string): string[] {
  const now = new Set(shellAssets(html));
  return kept.filter((p) => p.startsWith("/assets/") && /\.(js|css)$/.test(p) && !now.has(p));
}
