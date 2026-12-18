// Pure data logic for the Agents list: applying server messages, grouping
// into sections, ordering, age labels and the waiting queue. No DOM, no timers.

import type { Agent, Decision, Patch, Snapshot, Status } from "./protocol";

export type Agents = Record<string, Agent>;

export function fromSnapshot(snapshot: Snapshot): Agents {
  return Object.fromEntries(snapshot.agents.map((a) => [a.pane_id, a]));
}

export function applyPatch(agents: Agents, patch: Patch): Agents {
  const next = { ...agents };
  for (const [id, agent] of Object.entries(patch.agents ?? {})) {
    if (agent === null) delete next[id];
    else next[id] = agent;
  }
  return next;
}

/** Visual kind of a row, matching the mockup's T table. Unknown looks idle. */
export type Kind = "ask" | "done" | "working" | "idle";

export function kindOf(status: Status): Kind {
  switch (status) {
    case "blocked":
      return "ask";
    case "done":
      return "done";
    case "working":
      return "working";
    default:
      return "idle";
  }
}

export type SectionKey = "needs" | "working" | "idle";

/** A row of the list: an agent, or one of the decisions a blocked one waits on you for. */
export interface Row {
  key: string;
  agent: Agent;
  decision?: Decision;
}

export interface Section {
  key: SectionKey;
  title: string;
  rows: Row[];
}

/** An agent's rows: one for each decision, else the agent itself. */
function rowsOf(agent: Agent): Row[] {
  const decisions = agent.status === "blocked" ? (agent.decisions ?? []) : [];
  if (decisions.length === 0) return [{ key: agent.pane_id, agent }];
  return decisions.map((decision, i) => ({ key: i === 0 ? agent.pane_id : `${agent.pane_id} ${decision.id}`, agent, decision }));
}

const SECTIONS: { key: SectionKey; title: string }[] = [
  { key: "needs", title: "Needs you" },
  { key: "working", title: "Working" },
  { key: "idle", title: "Idle" },
];

function sectionOf(status: Status): SectionKey {
  if (status === "blocked" || status === "done") return "needs";
  if (status === "working") return "working";
  return "idle";
}

// Within Needs you, blocked agents come before done ones.
const RANK: Record<Status, number> = { blocked: 0, done: 1, working: 0, idle: 0, unknown: 0 };

function compare(a: Agent, b: Agent): number {
  return (
    RANK[a.status] - RANK[b.status] ||
    Date.parse(b.changed_at) - Date.parse(a.changed_at) ||
    b.state_change_seq - a.state_change_seq ||
    a.pane_id.localeCompare(b.pane_id)
  );
}

/** The non-empty sections in display order, rows sorted newest change first. */
export function sections(agents: Agents): Section[] {
  const all = Object.values(agents);
  return SECTIONS.map(({ key, title }) => ({
    key,
    title,
    rows: all
      .filter((a) => sectionOf(a.status) === key)
      .sort(compare)
      .flatMap(rowsOf),
  })).filter((s) => s.rows.length > 0);
}

/** "now" for working agents or under 10s, otherwise 40s, 2m, 1h, 3d since changed_at. */
export function ageLabel(agent: Agent, now: number, since = agent.changed_at): string {
  if (agent.status === "working") return "now";
  // Clamp: the phone's clock may run behind the server's.
  const s = Math.max(0, Math.floor((now - Date.parse(since)) / 1000));
  if (s < 10) return "now";
  if (s < 60) return `${s}s`;
  if (s < 3600) return `${Math.floor(s / 60)}m`;
  if (s < 86400) return `${Math.floor(s / 3600)}h`;
  return `${Math.floor(s / 86400)}d`;
}

/** Blocked agents in the order the list shows them. */
function waiting(agents: Agents): Agent[] {
  return Object.values(agents)
    .filter((a) => a.status === "blocked")
    .sort(compare);
}

/** How many decisions an agent waits on, with those that have no row of their own. */
function decisionCount(agent: Agent): number {
  const decisions = agent.decisions ?? [];
  return Math.max(decisions.length, 1) + (decisions[0]?.more ?? 0);
}

/** "1 of 3 waiting": the place of this agent's open decision among all that wait, or null if it isn't blocked. */
export function waitingPosition(agents: Agents, paneId: string): { index: number; total: number } | null {
  let index = 0;
  let total = 0;
  for (const a of waiting(agents)) {
    if (a.pane_id === paneId) index = total + 1;
    total += decisionCount(a);
  }
  return index === 0 ? null : { index, total };
}

/** The line under a decision: who asks, its workflow's phase, and the session. "the main agent" says so where others run too. */
export function decisionSource(agent: Agent, decision: Decision): string {
  return [decision.who, decision.phase, agent.name].filter(Boolean).join(" · ");
}

/**
 * The next agent in Needs you other than this one, in list order (blocked
 * ones first, then finished ones, as the list shows them), or null when none
 * is left.
 */
export function nextWaiting(agents: Agents, paneId: string): string | null {
  return (
    Object.values(agents)
      .filter((a) => sectionOf(a.status) === "needs" && a.pane_id !== paneId)
      .sort(compare)[0]?.pane_id ?? null
  );
}
