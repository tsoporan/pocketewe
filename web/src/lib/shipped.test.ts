import { expect, test } from "bun:test";
import { feedTime, fetchShipped, fromLine, itemTime, pickPeriod, spansDays, toneOf, type ShippedPeriod } from "./shipped";

const reply = (status: number, body: unknown): typeof fetch =>
  (async () => new Response(typeof body === "string" ? body : JSON.stringify(body), { status })) as unknown as typeof fetch;

test("fetchShipped passes a feed on", async () => {
  const feed = { fetched: "2026-01-15T14:03", error: "", periods: [], standup: "" };
  expect(await fetchShipped(reply(200, feed))).toEqual({ ok: true, feed });
});

test("fetchShipped says why there is no feed", async () => {
  expect(await fetchShipped(reply(502, { code: "feed_down", message: "Can't reach the feed at 127.0.0.1:7411." }))).toEqual({
    ok: false,
    message: "Can't reach the feed at 127.0.0.1:7411.",
  });
  expect(await fetchShipped(reply(404, "404 page not found"))).toEqual({ ok: false, message: "The computer answered 404." });
  expect(await fetchShipped(reply(200, { nope: true }))).toEqual({ ok: false, message: "The computer's answer isn't a Shipped feed." });
  const down = (async () => {
    throw new TypeError("Failed to fetch");
  }) as unknown as typeof fetch;
  expect((await fetchShipped(down)).ok).toBe(false);
});

test("feed times are local wall-clock unless they carry an offset", () => {
  expect(feedTime("2026-01-15T14:03")).toBe(new Date(2026, 0, 15, 14, 3).getTime());
  expect(feedTime("2026-01-15T14:03:00Z")).toBe(Date.UTC(2026, 0, 15, 14, 3));
  expect(feedTime("")).toBeNull();
  expect(feedTime("soon")).toBeNull();
});

test("fromLine", () => {
  const fetched = "2026-01-15T14:03";
  const at = new Date(2026, 0, 15, 14, 3).getTime();
  expect(fromLine("127.0.0.1:7411", fetched, at + 20000)).toBe("From 127.0.0.1:7411 · updated just now");
  expect(fromLine("127.0.0.1:7411", fetched, at + 3 * 60000)).toBe("From 127.0.0.1:7411 · updated 3 min ago");
  expect(fromLine("127.0.0.1:7411", "", at)).toBe("From 127.0.0.1:7411");
});

test("itemTime adds the day only for a span of days", () => {
  const at = "2026-01-13T09:05";
  const clock = itemTime(at, false);
  expect(clock).toContain("9");
  expect(itemTime(at, true).endsWith(clock)).toBe(true);
  expect(itemTime(at, true).length).toBeGreaterThan(clock.length);
  expect(itemTime("nope", true)).toBe("");
  expect(spansDays("today")).toBe(false);
  expect(spansDays("yesterday")).toBe(false);
  expect(spansDays("week")).toBe(true);
});

test("pickPeriod and toneOf", () => {
  const periods: ShippedPeriod[] = [
    { key: "today", label: "Today", count: 0, groups: [] },
    { key: "week", label: "7 days", count: 2, groups: [] },
  ];
  expect(pickPeriod(periods, "week")?.key).toBe("week");
  expect(pickPeriod(periods, "gone")?.key).toBe("today");
  expect(pickPeriod(periods, null)?.key).toBe("today");
  expect(pickPeriod([], "today")).toBeNull();
  expect(toneOf("plan")).toBe("plan");
  expect(toneOf("sparkly")).toBe("plain");
});
