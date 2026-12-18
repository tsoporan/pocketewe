// The Shipped tab's feed (--shipped-feed), as GET /api/shipped passes it on,
// and the words the tab shows. The feed does the grouping; this only reads it.

import { durationLabel } from "./words";

export interface ShippedItem {
  title: string;
  /** "repo#123". */
  ref: string;
  /** http(s), or "" when the feed gave none. */
  url: string;
  /** Local wall-clock "2026-01-15T14:03", or with an offset. */
  at: string;
  note: string;
}

export interface ShippedGroup {
  title: string;
  note: string;
  /** "plan", "kind" or "reviewed"; anything else is drawn plain. */
  tone: string;
  items: ShippedItem[];
}

export interface ShippedPeriod {
  key: string;
  label: string;
  count: number;
  groups: ShippedGroup[];
}

export interface ShippedFeed {
  fetched: string;
  /** The feed's own trouble; with periods, the data is shown under it. */
  error: string;
  periods: ShippedPeriod[];
  standup: string;
}

export type ShippedResult = { ok: true; feed: ShippedFeed } | { ok: false; message: string };

const TONES = new Set(["plan", "kind", "reviewed"]);

/** The tone a group is drawn in: one the app knows, else "plain". */
export function toneOf(tone: string): string {
  return TONES.has(tone) ? tone : "plain";
}

/** Reads the feed through the server. Never throws: a failure is a message to show. */
export async function fetchShipped(get: typeof fetch = fetch): Promise<ShippedResult> {
  let res: Response;
  try {
    res = await get("/api/shipped", { headers: { Accept: "application/json" }, cache: "no-store" });
  } catch {
    return { ok: false, message: "Can't reach the computer. Check the connection and try again." };
  }
  let body: unknown;
  try {
    body = await res.json();
  } catch {
    body = null;
  }
  if (!res.ok) {
    const message = (body as { message?: unknown } | null)?.message;
    return { ok: false, message: typeof message === "string" && message ? message : `The computer answered ${res.status}.` };
  }
  const feed = body as ShippedFeed | null;
  if (!feed || !Array.isArray(feed.periods)) return { ok: false, message: "The computer's answer isn't a Shipped feed." };
  return { ok: true, feed };
}

/** A feed time in ms: local wall-clock when it has no offset, as JavaScript reads "2026-01-15T14:03". */
export function feedTime(at: string): number | null {
  if (!at) return null;
  const ms = Date.parse(at);
  return Number.isNaN(ms) ? null : ms;
}

/** "From 127.0.0.1:7411 · updated 3 min ago". */
export function fromLine(host: string, fetched: string, now: number): string {
  const at = feedTime(fetched);
  if (at === null) return `From ${host}`;
  const ago = now - at;
  return `From ${host} · updated ${ago < 60000 ? "just now" : `${durationLabel(ago)} ago`}`;
}

const WEEKDAY = new Intl.DateTimeFormat(undefined, { weekday: "short" });
const CLOCK = new Intl.DateTimeFormat(undefined, { hour: "numeric", minute: "2-digit" });

/** An item's time: "14:03", or "Tue 14:03" when the period spans days. */
export function itemTime(at: string, withDay: boolean): string {
  const ms = feedTime(at);
  if (ms === null) return "";
  const d = new Date(ms);
  return withDay ? `${WEEKDAY.format(d)} ${CLOCK.format(d)}` : CLOCK.format(d);
}

/** Whether a period's items need their day: any period but today or yesterday. */
export function spansDays(key: string): boolean {
  return key !== "today" && key !== "yesterday";
}

/** The period to show: the one asked for if the feed has it, else the first. */
export function pickPeriod(periods: ShippedPeriod[], key: string | null): ShippedPeriod | null {
  return periods.find((p) => p.key === key) ?? periods[0] ?? null;
}
