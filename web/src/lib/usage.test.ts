import { expect, test } from "bun:test";
import type { RequestBody, UsageEvent } from "./protocol";
import type { RequestResult, Socket } from "./socket";
import { Usage, clip, kept } from "./usage";

function memory() {
  const m = new Map<string, string>();
  return { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v), removeItem: (k: string) => void m.delete(k) };
}

/** A log on a link that can be up or down, and what it sent. */
function rig(store: ReturnType<typeof memory> | null = null) {
  const sent: UsageEvent[][] = [];
  const link = { up: true };
  const u = new Usage();
  u.connect(
    (events) => {
      if (link.up) sent.push(events);
      return link.up;
    },
    () => ({ view: "agent", pane: "w1:p2", status: "working" }),
    store,
  );
  return { u, link, sent, all: () => sent.flat() };
}

test("events are numbered, say where they were, and wait for a connection", () => {
  const { u, link, sent, all } = rig();
  link.up = false;
  u.record("opened"); // before any snapshot
  u.enable(true);
  u.record("tap", { what: "Show terminal" });
  u.flush();
  expect(sent).toEqual([]);
  link.up = true;
  u.flush();
  u.flush();
  expect(sent.length).toBe(1);
  expect(all().map((e) => [e.n, e.type, e.view, e.pane, e.status, e.what])).toEqual([
    [1, "opened", "agent", "w1:p2", "working", undefined],
    [2, "tap", "agent", "w1:p2", "working", "Show terminal"],
  ]);
  expect(all()[0]!.page).toBe(all()[1]!.page);
});

test("without the flag nothing is kept or sent", () => {
  const { u, sent } = rig();
  u.record("opened");
  u.enable(false);
  u.record("tap");
  u.flush();
  expect(sent).toEqual([]);
  expect(u.recent(10)).toEqual([]);
});

test("a long wait keeps the latest, in messages the server can read", () => {
  const { u, link, sent, all } = rig();
  u.enable(true);
  link.up = false;
  for (let i = 0; i < 1000; i++) u.record("request", { text: "─".repeat(2000) });
  link.up = true;
  u.flush();
  expect(all().length).toBe(400);
  expect(all().at(-1)!.n).toBe(1000);
  for (const events of sent) expect(new TextEncoder().encode(JSON.stringify({ type: "usage", events })).length).toBeLessThan(64 * 1024);
});

test("a request is recorded with its result, and passed on as it was", async () => {
  const { u, all } = rig();
  u.enable(true);
  const asked: RequestBody[] = [];
  const socket = {
    request: async (body: RequestBody): Promise<RequestResult> => {
      asked.push(body);
      return body.type === "prompt" ? { ok: true } : { ok: false, error: { code: "agent_blocked", message: "" } };
    },
  } as unknown as Socket;
  const wrapped = u.wrap(socket);
  const prompt: RequestBody = { type: "prompt", pane_id: "w1:p2", text: "Try again" };
  expect(await wrapped.request(prompt)).toEqual({ ok: true });
  const r = await wrapped.request({ type: "text", pane_id: "w1:p2", text: "hunter2" });
  expect(r.ok).toBe(false);
  await wrapped.request({ type: "feedback", note_id: "a", at: "", text: "Nice", context: {} });
  u.flush();
  expect(asked.length).toBe(3);
  expect(asked[0]).toBe(prompt);
  expect(all().map((e) => [e.request, e.result, e.text, e.chars])).toEqual([
    ["prompt", "ok", "Try again", undefined],
    ["text", "agent_blocked", undefined, 7],
  ]);
});

test("what is typed into the terminal is never kept", () => {
  expect(JSON.stringify(kept({ type: "text", pane_id: "w1:p2", text: "hunter2" }))).not.toContain("hunter2");
  // Nor a push endpoint, which lets anyone who has it send to the phone.
  expect(kept({ type: "push.get", endpoint: "https://push.example/secret" })).toEqual({});
});

/** An element at a place in the page. */
const at = (place: number) => ({ place, compareDocumentPosition: (o: { place: number }) => (o.place > place ? 4 : 2) }) as unknown as HTMLElement;

test("layers are in the page's order, and a change of them is one screen", async () => {
  const { u, all } = rig();
  u.enable(true);
  const close = u.layer("answer ask 0d2e88bd")(at(1));
  const closeTerminal = u.layer("terminal")(at(2));
  await null;
  // The question changes under the terminal: its sheet goes and another comes.
  close();
  const closeNext = u.layer("answer ask 77aa01bc")(at(1));
  await null;
  expect(u.where().over).toEqual(["answer ask 77aa01bc", "terminal"]);
  closeNext();
  closeTerminal();
  await null;
  u.screen(); // nothing changed
  await null;
  expect(u.top()).toBeNull();
  u.flush();
  expect(all().map((e) => e.over)).toEqual([["answer ask 0d2e88bd", "terminal"], ["answer ask 77aa01bc", "terminal"], undefined]);
});

test("what couldn't be sent is there for the next page, once", () => {
  const store = memory();
  const first = rig(store);
  first.u.enable(true);
  first.link.up = false;
  first.u.record("from_notification");
  first.u.leave();
  const second = rig(store);
  second.u.record("opened");
  second.u.enable(true);
  expect(second.all().map((e) => e.type)).toEqual(["from_notification", "opened"]);
  second.u.leave();
  const third = rig(store);
  third.u.enable(true);
  expect(third.sent).toEqual([]);
});

test("what was put aside and then sent isn't sent again by the next page", () => {
  const store = memory();
  const first = rig(store);
  first.u.enable(true);
  first.link.up = false;
  first.u.record("hidden");
  first.u.leave();
  first.link.up = true; // back in view
  first.u.flush();
  expect(first.all().length).toBe(1);
  const next = rig(store);
  next.u.enable(true);
  expect(next.sent).toEqual([]);
});

test("a cut never splits an emoji in half", () => {
  const s = "Finished · 8:08 AM ET · 😀 and more";
  for (let max = 2; max < s.length; max++) {
    const out = clip(s, max);
    expect(out.length).toBeLessThanOrEqual(max);
    expect(out.endsWith("…")).toBe(true);
    expect(JSON.parse(JSON.stringify(out))).toBe(out);
    expect(out).not.toMatch(/[\uD800-\uDBFF](?![\uDC00-\uDFFF])/);
  }
  expect(clip("short", 10)).toBe("short");
});
