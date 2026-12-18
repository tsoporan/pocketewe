import { expect, test } from "bun:test";
import { fetchRole, isShell, pageHeaders, pageState, shellAssets, staleAssets } from "./shell";

const origin = "https://node.example.ts.net";
const page = `<!doctype html><html><head>
<link rel="icon" href="/favicon.svg" type="image/svg+xml" />
<link rel="manifest" href="/manifest.webmanifest" />
<script type="module" crossorigin src="/assets/index-C7fqciXI.js"></script>
<link rel="stylesheet" crossorigin href="/assets/index-D6nmul19.css">
</head><body><div id="app"></div></body></html>`;

test("the worker keeps the app's pages and hashed files, nothing else", () => {
  const role = (url: string, mode = "navigate", method = "GET") => fetchRole({ url: origin + url, mode, method }, origin);
  expect(role("/")).toBe("page");
  expect(role("/agents")).toBe("page");
  expect(role("/?x=1#agent=w1:p1")).toBe("page");
  expect(role("/assets/index-C7fqciXI.js", "cors")).toBe("asset");
  expect(role("/assets/inter-latin-400-normal-C38fXH4l.woff2", "cors")).toBe("asset");
  // Not pages: the API, the socket, files that aren't the app, and what isn't a navigation.
  expect(role("/api/shipped")).toBe(null);
  expect(role("/ws")).toBe(null);
  expect(role("/sw.js")).toBe(null);
  expect(role("/manifest.webmanifest")).toBe(null);
  expect(role("/", "cors")).toBe(null);
  expect(role("/", "navigate", "POST")).toBe(null);
  expect(fetchRole({ url: "https://elsewhere.example/", mode: "navigate", method: "GET" }, origin)).toBe(null);
});

test("a page's own files are its script and stylesheet", () => {
  expect(shellAssets(page)).toEqual(["/assets/index-C7fqciXI.js", "/assets/index-D6nmul19.css"]);
  expect(isShell(page)).toBe(true);
  // An error page is never kept as the app.
  expect(isShell("<p>the web app is not built; run just build</p>")).toBe(false);
});

test("a new build drops the old build's script and stylesheet, and keeps the fonts", () => {
  const kept = ["/", "/assets/index-OLD.js", "/assets/index-OLD.css", "/assets/index-C7fqciXI.js", "/assets/index-D6nmul19.css", "/assets/inter-latin-400-normal-C38fXH4l.woff2"];
  expect(staleAssets(kept, page)).toEqual(["/assets/index-OLD.js", "/assets/index-OLD.css"]);
});

test("a kept page carries the server's CSP and framing rule, and isn't kept without a CSP", () => {
  const csp = "default-src 'self'; frame-ancestors 'none'";
  const kept = pageHeaders(new Headers({ "Content-Security-Policy": csp, "X-Frame-Options": "DENY", "Set-Cookie": "x=1", ETag: '"abc"' }));
  expect(kept?.get("Content-Security-Policy")).toBe(csp);
  expect(kept?.get("X-Frame-Options")).toBe("DENY");
  expect(kept?.get("Content-Type")).toBe("text/html; charset=utf-8");
  expect(kept?.get("Set-Cookie")).toBe(null);
  expect(pageHeaders(new Headers({ "X-Frame-Options": "DENY" }))).toBe(null);
  // A policy change alone is a new page.
  const other = pageHeaders(new Headers({ "Content-Security-Policy": csp + "; img-src 'self'", "X-Frame-Options": "DENY" }));
  expect(pageState(page, kept!)).not.toBe(pageState(page, other!));
  expect(pageState(page, kept!)).toBe(pageState(page, pageHeaders(kept!)!));
});
