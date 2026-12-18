import { expect, test } from "bun:test";
import { fetchRole, isShell, shellAssets, staleAssets } from "./shell";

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
