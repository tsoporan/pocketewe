// Hash routing: "#agent=<pane_id>" is an agent, SETTINGS_HASH is Settings,
// NEW_HASH is New task, SHIPPED_HASH is the Shipped tab; anything else, such as no hash or LIST_HASH, is the
// Agents list.

export type Route = { view: "list" } | { view: "shipped" } | { view: "settings" } | { view: "new" } | { view: "agent"; paneId: string };

export const SETTINGS_HASH = "#settings";
export const NEW_HASH = "#/new";
export const SHIPPED_HASH = "#shipped";

export function parseRoute(hash: string): Route {
  if (hash === SETTINGS_HASH) return { view: "settings" };
  if (hash === NEW_HASH) return { view: "new" };
  if (hash === SHIPPED_HASH) return { view: "shipped" };
  const params = new URLSearchParams(hash.replace(/^#/, ""));
  const paneId = params.get("agent");
  return paneId ? { view: "agent", paneId } : { view: "list" };
}

/** The hash without the mark a notification's link has (tappedUrl in notify.ts), or null when it has none. */
export function takeTapped(hash: string): string | null {
  const params = new URLSearchParams(hash.replace(/^#/, ""));
  if (params.get("from") !== "notification") return null;
  const paneId = params.get("agent");
  return paneId ? agentHash(paneId) : LIST_HASH;
}

export const LIST_HASH = "#agents";

export function agentHash(paneId: string): string {
  return `#${new URLSearchParams({ agent: paneId })}`;
}
