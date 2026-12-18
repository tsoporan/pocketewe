import { expect, test } from "bun:test";
import { LIST_HASH, NEW_HASH, SETTINGS_HASH, SHIPPED_HASH, agentHash, parseRoute, takeTapped } from "./route";
import { tappedUrl } from "./notify";

test("parseRoute", () => {
  expect(parseRoute("")).toEqual({ view: "list" });
  expect(parseRoute("#")).toEqual({ view: "list" });
  expect(parseRoute(LIST_HASH)).toEqual({ view: "list" });
  expect(parseRoute("#agent=")).toEqual({ view: "list" });
  expect(parseRoute("#agent=w1:p1")).toEqual({ view: "agent", paneId: "w1:p1" });
  expect(parseRoute("#agent=w1%3Ap1")).toEqual({ view: "agent", paneId: "w1:p1" });
  expect(parseRoute(SETTINGS_HASH)).toEqual({ view: "settings" });
  expect(parseRoute(NEW_HASH)).toEqual({ view: "new" });
  expect(parseRoute(SHIPPED_HASH)).toEqual({ view: "shipped" });
});

test("agentHash round-trips through parseRoute", () => {
  for (const id of ["w1:p1", "w10:p2", "a b&c=d#e"]) {
    expect(parseRoute(agentHash(id))).toEqual({ view: "agent", paneId: id });
  }
});

test("a notification's link is marked, and the mark comes off", () => {
  const at = "https://pocket.example.ts.net";
  const agent = new URL(tappedUrl(`${at}/#agent=w1%3Ap2`));
  expect(parseRoute(agent.hash)).toEqual({ view: "agent", paneId: "w1:p2" });
  expect(takeTapped(agent.hash)).toBe("#agent=w1%3Ap2");
  const root = new URL(tappedUrl(`${at}/`));
  expect(parseRoute(root.hash)).toEqual({ view: "list" });
  expect(takeTapped(root.hash)).toBe(LIST_HASH);
  expect(takeTapped("#agent=w1%3Ap2")).toBeNull();
  expect(takeTapped("")).toBeNull();
});
