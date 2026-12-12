import { expect, test } from "bun:test";
import { Outbox, aboutWords, type Note } from "./feedback";
import type { RequestBody } from "./protocol";
import type { RequestResult } from "./socket";

const note = (id: string): Note => ({ id, at: "2026-12-12T10:00:00Z", text: `note ${id}`, context: { view: "list" } });
const lost: RequestResult = { ok: false, error: { code: "lost", message: "" } };

function memory() {
  const m = new Map<string, string>();
  return { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v) };
}

test("a note waits on the phone until the server has it", async () => {
  const store = memory();
  const box = new Outbox(store);
  box.add(note("a"));
  box.add(note("b"));
  await box.flush(async () => lost);
  expect(box.waiting).toBe(2);

  // The page was closed and opened again.
  const later = new Outbox(store);
  const got: RequestBody[] = [];
  await later.flush(async (b) => {
    got.push(b);
    return { ok: true };
  });
  expect(got).toEqual([
    { type: "feedback", note_id: "a", at: "2026-12-12T10:00:00Z", text: "note a", context: { view: "list" } },
    { type: "feedback", note_id: "b", at: "2026-12-12T10:00:00Z", text: "note b", context: { view: "list" } },
  ]);
  expect(new Outbox(store).waiting).toBe(0);
});

test("one that is refused doesn't hold up the rest", async () => {
  const box = new Outbox(memory());
  box.add(note("a"));
  box.add(note("b"));
  await box.flush(async (b) => (b.type === "feedback" && b.note_id === "a" ? lost : { ok: true }));
  expect(box.waiting).toBe(1);
});

test("a note added while another is on its way goes too", async () => {
  const box = new Outbox(memory());
  box.add(note("a"));
  const got: string[] = [];
  const request = async (b: RequestBody): Promise<RequestResult> => {
    if (b.type === "feedback") got.push(b.note_id);
    if (got.length === 1) box.add(note("b"));
    return { ok: true };
  };
  const first = box.flush(request);
  await box.flush(request);
  expect(got).toEqual(["a", "b"]);
  expect(box.waiting).toBe(0);
  await first;
});

test("a note whose screen is refused goes without it", async () => {
  const box = new Outbox(memory());
  box.add(note("a"));
  const contexts: unknown[] = [];
  await box.flush(async (b) => {
    if (b.type === "feedback") contexts.push(b.context);
    return contexts.length === 1 ? { ok: false, error: { code: "too_long", message: "" } } : { ok: true };
  });
  expect(contexts).toEqual([{ view: "list" }, {}]);
  expect(box.waiting).toBe(0);
});

test("storage that is blocked or broken loses nothing on the page", async () => {
  const broken = new Outbox({ getItem: () => "{nonsense", setItem: () => { throw new Error("full"); } });
  broken.add(note("a"));
  expect(broken.waiting).toBe(1);
  const none = new Outbox(null);
  none.add(note("a"));
  expect(none.waiting).toBe(1);
});

test("aboutWords", () => {
  expect(aboutWords({ view: "list" }, null)).toBe("The list of agents");
  expect(aboutWords({ view: "agent" }, "Fix login")).toBe("Fix login");
  expect(aboutWords({ view: "agent", over: ["answer ask 0d2e88bd", "terminal"] }, "Fix login")).toBe("Fix login · terminal");
  expect(aboutWords({ view: "agent", over: ["answer ask 0d2e88bd"] }, null)).toBe("An agent · its question");
});
