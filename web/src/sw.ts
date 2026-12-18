// The service worker, served at /sw.js with scope /. It handles pushes and
// taps on their notifications (a tap on Allow once or Don't allow POSTs
// /api/answer), and keeps the app shell on the phone (lib/shell.ts) so a
// cold start opens at once and doesn't wait for the tailnet. Type-checked
// by tsconfig.sw.json.

import {
  answeredAction,
  answerOutcome,
  answerRequest,
  clickTarget,
  closesOnClear,
  hostLabel,
  parsePayload,
  pushAction,
  sendingNotice,
  tappedUrl,
} from "./lib/notify";
import type { AnswerOutcome } from "./lib/notify";
import { PAGE_KEY, SHELL_CACHE, fetchRole, isShell, pageHeaders, pageState, shellAssets, staleAssets } from "./lib/shell";

declare const self: ServiceWorkerGlobalScope;

// How long a tap waits for POST /api/answer. The server bounds its herdr
// calls well inside this.
const answerTimeoutMs = 15_000;

// A new version takes over at once, and controls the open windows so a tap can navigate them.
self.addEventListener("install", () => void self.skipWaiting());
self.addEventListener("activate", (event) =>
  event.waitUntil(
    (async () => {
      // An older shell cache, from a worker that kept it under another name.
      for (const name of await caches.keys()) if (name.startsWith("shell-") && name !== SHELL_CACHE) await caches.delete(name);
      await self.clients.claim();
    })(),
  ),
);

// The page comes from the phone when it has one, and is checked against the
// server meanwhile; a new build is kept with its files and the open pages
// told, so the next start is the new one (App.svelte reloads). Assets are
// kept as they load: their URLs carry their content hash.
self.addEventListener("fetch", (event) => {
  const role = fetchRole(event.request, self.location.origin);
  if (role === "page") event.respondWith(page(event));
  else if (role === "asset") event.respondWith(asset(event.request));
});

async function page(event: FetchEvent): Promise<Response> {
  const cache = await caches.open(SHELL_CACHE);
  const kept = await cache.match(PAGE_KEY);
  // Read a copy now: the browser reads the kept one as it's returned.
  const keptState = kept ? kept.clone().text().then((html) => pageState(html, kept.headers)) : null;
  const checked = refreshPage(cache, keptState);
  if (kept) {
    event.waitUntil(checked.then((r) => (r?.changed ? tellNewBuild(event.resultingClientId) : undefined)));
    return kept;
  }
  // The first start, or the cache was cleared: the network, as before.
  return (await checked)?.page ?? fetch(event.request);
}

/**
 * Tells the open pages a new build is kept. The page this start is loading
 * isn't among the open ones until it runs: clients.get waits for it.
 */
async function tellNewBuild(loading: string) {
  const pages: Client[] = [...(await self.clients.matchAll({ type: "window" }))];
  const starting = loading ? await self.clients.get(loading) : undefined;
  if (starting && !pages.some((c) => c.id === starting.id)) pages.push(starting);
  for (const c of pages) c.postMessage({ type: "new-build" });
}

/** Fetches the page; keeps it when it changed, its files first. Returns it and whether it replaced a kept one, or null when it couldn't. */
async function refreshPage(cache: Cache, keptState: Promise<string> | null): Promise<{ page: Response; changed: boolean } | null> {
  try {
    const res = await fetch(PAGE_KEY, { cache: "no-cache", credentials: "same-origin" });
    const html = await res.text();
    // Kept with the server's CSP and framing rule, or not at all.
    const headers = pageHeaders(res.headers);
    if (!res.ok || !isShell(html) || !headers) return null;
    const fresh = () => new Response(html, { headers });
    const old = keptState ? await keptState : null;
    if (pageState(html, headers) === old) return { page: fresh(), changed: false };
    // Its files before the page: a kept page always has its files.
    await cache.addAll(shellAssets(html));
    await cache.put(PAGE_KEY, fresh());
    const keys = (await cache.keys()).map((r) => new URL(r.url).pathname);
    for (const p of staleAssets(keys, html)) await cache.delete(p);
    return { page: fresh(), changed: old !== null };
  } catch {
    return null; // offline or the node is down: the kept page stands
  }
}

async function asset(req: Request): Promise<Response> {
  const cache = await caches.open(SHELL_CACHE);
  const kept = await cache.match(req);
  if (kept) return kept;
  const res = await fetch(req);
  if (res.ok) await cache.put(req, res.clone());
  return res;
}

self.addEventListener("push", (event) => {
  const action = pushAction(parsePayload(event.data?.text()));
  event.waitUntil(
    (async () => {
      if (action.do === "show") return self.registration.showNotification(action.title, action.options);
      for (const n of await self.registration.getNotifications({ tag: action.tag })) if (closesOnClear(n.data)) n.close();
    })(),
  );
});

self.addEventListener("notificationclick", (event) => {
  event.notification.close();
  const request = answerRequest(event.action, event.notification.data);
  if (request) {
    const { data, tag } = event.notification;
    event.waitUntil(
      (async () => {
        const sending = sendingNotice(data, tag);
        await self.registration.showNotification(sending.title, sending.options);
        let outcome: AnswerOutcome = null;
        try {
          const res = await fetch("/api/answer", {
            method: "POST",
            credentials: "same-origin",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify(request.body),
            // A hung node must not leave "sending" up until the browser
            // ends the worker; the abort is shown as "Couldn't reach".
            signal: AbortSignal.timeout(answerTimeoutMs),
          });
          outcome = answerOutcome(await res.json());
        } catch {
          // Offline, timed out, or a response that isn't JSON: shown as
          // "Couldn't reach".
        }
        const n = answeredAction(request.choice, outcome, data, tag, hostLabel(self.location.hostname));
        await self.registration.showNotification(n.title, n.options);
      })(),
    );
    return;
  }
  const url = tappedUrl(clickTarget(event.notification.data, self.location.origin));
  event.waitUntil(
    (async () => {
      const [win] = await self.clients.matchAll({ type: "window" });
      if (!win) return void (await self.clients.openWindow(url));
      // Focus first, while the tap still counts as the user's.
      const focused = await win.focus();
      await focused.navigate(url);
    })(),
  );
});
