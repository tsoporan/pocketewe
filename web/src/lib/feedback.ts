// Feedback written in the app (--usage-log). A note is kept on the phone until
// the server has it, so one written with no connection isn't lost: that may be
// the very thing it's about.

import type { RequestBody } from "./protocol";
import type { RequestResult } from "./socket";
import type { Where } from "./usage";

export interface Note {
  id: string;
  at: string; // RFC3339
  text: string;
  /** What was on screen when the button was tapped. */
  context: Record<string, unknown>;
}

const KEY = "pocketewe:feedback";
const MAX_NOTES = 50;

type Store = Pick<Storage, "getItem" | "setItem">;

export class Outbox {
  #notes: Note[];
  #sending: Promise<void> | null = null;
  #store: Store | null;

  constructor(store: Store | null) {
    this.#store = store;
    try {
      const kept: unknown = JSON.parse(store?.getItem(KEY) ?? "[]");
      this.#notes = Array.isArray(kept) ? (kept as Note[]) : [];
    } catch {
      this.#notes = [];
    }
  }

  get waiting(): number {
    return this.#notes.length;
  }

  add(note: Note) {
    this.#notes = [...this.#notes, note].slice(-MAX_NOTES);
    this.#keep();
  }

  /** Sends each note; one that isn't acked stays for the next time. The id lets the server drop a second copy. */
  flush(request: (body: RequestBody) => Promise<RequestResult>): Promise<void> {
    this.#sending ??= this.#send(request).finally(() => (this.#sending = null));
    return this.#sending;
  }

  async #send(request: (body: RequestBody) => Promise<RequestResult>) {
    const tried = new Set<string>();
    // Looked up each time: a note can be added while another is on its way.
    for (let n: Note | undefined = this.#notes[0]; n; n = this.#notes.find((x) => !tried.has(x.id))) {
      const { id, at, text, context } = n;
      tried.add(id);
      let r = await request({ type: "feedback", note_id: id, at, text, context });
      // Refused for good, which only what goes with it can cause: the words matter more.
      if (!r.ok && (r.error.code === "too_long" || r.error.code === "invalid_request"))
        r = await request({ type: "feedback", note_id: id, at, text, context: {} });
      if (!r.ok) continue;
      this.#notes = this.#notes.filter((x) => x.id !== id);
      this.#keep();
    }
  }

  #keep() {
    try {
      this.#store?.setItem(KEY, JSON.stringify(this.#notes));
    } catch {
      // Storage full or blocked: the notes last as long as the page.
    }
  }
}

/** The line under the sheet's title: what the note is about. */
export function aboutWords(where: Where, agent: string | null): string {
  const views: Record<string, string> = { list: "The list of agents", settings: "Settings", new: "New agent" };
  const view = where.view === "agent" ? (agent ?? "An agent") : (views[where.view] ?? where.view);
  const top = where.over?.at(-1);
  if (!top) return view;
  // "answer permission 0d2e88bd" is the answer sheet of that question.
  return `${view} · ${top.startsWith("answer ") ? "its question" : top}`;
}
