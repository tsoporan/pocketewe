// The usage log (--usage-log), the app's side: what its owner opens, taps and
// sends, so the app can be improved from how it's used. Events are numbered
// and buffered here, and go to the server's private usage.jsonl while the app
// is connected. When the server doesn't keep the log, nothing is kept here
// either. What is typed into the terminal never goes in, only its length: it
// can be a password.

import type { RequestBody, UsageEvent } from "./protocol";
import type { Socket } from "./socket";

/** The screen: the view, its agent, and the layers open over it, lowest first. */
export interface Where {
  view: string;
  pane?: string;
  status?: string;
  over?: string[];
}

type Store = Pick<Storage, "getItem" | "setItem" | "removeItem">;

/** Events kept while there's no connection; the oldest go first. */
const MAX_BUFFER = 400;
/** One message's events, and its size in bytes: the server reads at most 64 KB. */
const MAX_SEND = 50;
const MAX_SEND_BYTES = 40_000;
/** How much of a sent text is kept, in characters. */
const MAX_TEXT = 2000;
const MAX_LABEL = 60;
const FLUSH_AFTER = 2000;
const KEY = "pocketewe:usage";

export class Usage {
  #send: (events: UsageEvent[]) => boolean = () => false;
  #view: () => Where = () => ({ view: "" });
  #on: boolean | null = null; // null until a snapshot says
  #waiting: UsageEvent[] = [];
  #recent: UsageEvent[] = [];
  #n = 0;
  #page = Math.random().toString(36).slice(2, 8);
  #layers: { name: string; node: HTMLElement }[] = [];
  #screen = "";
  #settling = false;
  #store: Store | null = null;
  #stored = false; // leave() left events in the store
  #typing: { field: string; chars: number; since: number } | null = null;
  #timer: ReturnType<typeof setTimeout> | undefined;

  /** Says how to send, what view is open, and where events wait while the page is closed (leave). */
  connect(send: (events: UsageEvent[]) => boolean, view: () => Where, store: Store | null) {
    this.#send = send;
    this.#view = view;
    this.#store = store;
    try {
      const kept: unknown = JSON.parse(store?.getItem(KEY) ?? "[]");
      if (Array.isArray(kept)) this.#waiting = [...(kept as UsageEvent[]), ...this.#waiting];
      store?.removeItem(KEY);
    } catch {
      // Blocked or broken storage: only what waited is lost.
    }
  }

  /** The page may be about to go (hidden, or a reload): sends what it can and keeps the rest for the next one. */
  leave() {
    this.flush();
    if (!this.#waiting.length) return;
    try {
      this.#store?.setItem(KEY, JSON.stringify(this.#waiting));
      this.#stored = true;
    } catch {
      // Storage full or blocked.
    }
  }

  /** A snapshot came: whether the server keeps the log. */
  enable(on: boolean) {
    this.#on = on;
    if (!on) this.#waiting = this.#recent = [];
    this.flush();
  }

  where(): Where {
    const over = this.#stack().map((l) => l.name);
    return { ...this.#view(), ...(over.length ? { over } : {}) };
  }

  /** The element on top, if a layer is open. */
  top(): HTMLElement | null {
    return this.#stack().at(-1)?.node ?? null;
  }

  /** The layers, lowest first: the page has them in that order. The order they opened in isn't it: a question can change under the terminal. */
  #stack() {
    return [...this.#layers].sort((a, b) => (a.node.compareDocumentPosition(b.node) & 4 /* b follows */ ? -1 : 1));
  }

  /** The last n events, oldest first, with long texts cut. */
  recent(n: number): UsageEvent[] {
    return this.#recent.slice(-n).map((e) => (typeof e.text === "string" ? { ...e, text: clip(e.text, 200) } : e));
  }

  record(type: string, fields: Record<string, unknown> = {}) {
    if (this.#on === false) return;
    const e: UsageEvent = { page: this.#page, n: ++this.#n, at: new Date().toISOString(), type, ...this.where(), ...fields };
    this.#waiting = [...this.#waiting, e].slice(-MAX_BUFFER);
    this.#recent = [...this.#recent, e].slice(-50);
    this.#timer ??= setTimeout(() => this.flush(), FLUSH_AFTER);
  }

  /** Sends what is waiting, if connected; what doesn't go waits for the next time. */
  flush() {
    clearTimeout(this.#timer);
    this.#timer = undefined;
    if (!this.#on) return;
    while (this.#waiting.length) {
      const some: UsageEvent[] = [];
      let size = 0;
      for (const e of this.#waiting.slice(0, MAX_SEND)) {
        size += new TextEncoder().encode(JSON.stringify(e)).length + 1;
        if (some.length && size > MAX_SEND_BYTES) break;
        some.push(e);
      }
      if (!this.#send(some)) return;
      this.#waiting = this.#waiting.slice(some.length);
    }
    if (!this.#stored) return;
    this.#stored = false; // the page stayed after all, and they've gone
    this.#store?.removeItem(KEY);
  }

  /** Records the screen if it isn't the one last recorded, once every layer that opens or closes with this one has. */
  screen() {
    if (this.#settling) return;
    this.#settling = true;
    queueMicrotask(() => {
      this.#settling = false;
      const { view, pane, over } = this.where();
      const now = [view, pane, ...(over ?? [])].join("\n");
      if (now === this.#screen) return;
      this.#screen = now;
      this.record("screen");
    });
  }

  /** An attachment for a layer's element: the layer is open while it's there. */
  layer(name: string) {
    return (node: HTMLElement) => {
      const l = { name, node };
      this.#layers.push(l);
      this.screen();
      return () => {
        this.#layers = this.#layers.filter((x) => x !== l);
        this.screen();
      };
    };
  }

  /**
   * A tap anywhere. One on nothing that can be tapped counts too: it shows what
   * looks like a button and isn't. That is named by where it is, not by its
   * words, which can be the agent's.
   */
  tap(target: EventTarget | null) {
    if (!(target instanceof Element) || target.closest("[data-feedback]")) return;
    const hit = target.closest("button, a, summary, label, input, textarea");
    if (hit instanceof HTMLInputElement || hit instanceof HTMLTextAreaElement) return; // typed() has it
    if (hit) this.record("tap", { what: labelOf(hit) });
    else this.record("tap", { nothing: true, what: [target.tagName.toLowerCase(), target.closest("[aria-label]")?.getAttribute("aria-label")].filter(Boolean).join(" in ") });
  }

  /** A field changed. The text isn't kept; request has what was sent. */
  typed(target: EventTarget | null) {
    if (!(target instanceof HTMLInputElement || target instanceof HTMLTextAreaElement) || target.closest("[data-feedback]")) return;
    const field = target.labels?.[0]?.textContent?.trim() || target.getAttribute("aria-label") || target.id;
    if (this.#typing && this.#typing.field !== field) this.doneTyping(false);
    this.#typing ??= { field, chars: 0, since: Date.now() };
    this.#typing.chars = target.value.length;
  }

  /** The field was left, or what was in it was sent. */
  doneTyping(sent: boolean) {
    const t = this.#typing;
    this.#typing = null;
    if (t) this.record("typed", { field: t.field, chars: t.chars, secs: Math.round((Date.now() - t.since) / 1000), sent });
  }

  /** The socket with its requests recorded: what was asked, how it ended and how long it took. */
  wrap(socket: Socket): Socket {
    return {
      ...socket,
      request: async (body) => {
        if (body.type === "feedback") return socket.request(body);
        const what = kept(body);
        if ("text" in what || "chars" in what) this.doneTyping(true);
        const from = Date.now();
        const r = await socket.request(body);
        this.record("request", { request: body.type, ...what, result: r.ok ? "ok" : r.error.code, ms: Date.now() - from });
        return r;
      },
    };
  }
}

/** What the log keeps of a request. */
export function kept(body: RequestBody): Record<string, unknown> {
  switch (body.type) {
    case "prompt":
      return { to: body.pane_id, text: clip(body.text, MAX_TEXT) };
    case "queue.add":
      return { to: "pane_id" in body.target ? body.target.pane_id : body.target.workspace_id, text: clip(body.text, MAX_TEXT) };
    case "start":
      return { to: body.workspace_id, kind: body.kind, text: clip(body.task, MAX_TEXT) };
    case "answer":
      return { to: body.pane_id, question: body.question_id.slice(0, 8), option: body.option, ...(body.note ? { text: clip(body.note, MAX_TEXT) } : {}) };
    case "keys":
      return { to: body.pane_id, keys: body.keys };
    case "text": // into the terminal: it can be a password
      return { to: body.pane_id, chars: body.text.length };
    case "rename":
    case "focus_on_desktop":
      return { to: body.pane_id };
    default:
      return {};
  }
}

// Cut to at most max UTF-16 units, never between the two halves of an emoji:
// half of one is a lone surrogate, which most JSON readers refuse.
export function clip(s: string, max: number): string {
  if (s.length <= max) return s;
  let end = max - 1;
  if (/[\uD800-\uDBFF]/.test(s[end - 1] ?? "")) end--;
  return `${s.slice(0, end)}…`;
}

function labelOf(el: Element): string {
  return clip((el.getAttribute("aria-label") ?? el.textContent ?? "").trim().replace(/\s+/g, " "), MAX_LABEL);
}

/** The page's one log. */
export const usage = new Usage();
