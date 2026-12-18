<script lang="ts">
  import { untrack } from "svelte";
  import { type Agents, applyPatch, fromSnapshot, sections } from "./lib/agents";
  import type { Detail, Expiry, QueueItem, Role, ServerMessage, StartJob, StartKind, Workspace } from "./lib/protocol";
  import { staleNotifications } from "./lib/push";
  import { agentItems, waitingCount } from "./lib/queue";
  import { Outbox, aboutWords } from "./lib/feedback";
  import { LIST_HASH, NEW_HASH, SETTINGS_HASH, SHIPPED_HASH, parseRoute, takeTapped } from "./lib/route";
  import { workspaceList } from "./lib/start";
  import { connect, type Link } from "./lib/socket";
  import { usage } from "./lib/usage";
  import { expiryBody, expiryTitle, linkWords } from "./lib/words";
  import AgentRow from "./AgentRow.svelte";
  import AgentView from "./AgentView.svelte";
  import ExpirySheet from "./ExpirySheet.svelte";
  import Feedback from "./Feedback.svelte";
  import NewTask from "./NewTask.svelte";
  import Settings from "./Settings.svelte";
  import Shipped from "./Shipped.svelte";

  let agents: Agents = $state({});
  // Work lined up for agents, replaced whole by the snapshot and by any patch that carries it.
  let lined = $state<QueueItem[]>([]);
  // herdr's workspaces, and what New task may start: the kinds, and every login's start jobs.
  let workspaces = $state<Record<string, Workspace>>({});
  let startKinds = $state<StartKind[]>([]);
  let starts = $state<StartJob[]>([]);
  // The workspace of the agent last opened: New task's default "Where".
  let lastWorkspace = $state<string | null>(null);
  let host = $state("");
  // Until the first snapshot says otherwise, nothing that sends input is shown.
  let role = $state<Role>("reader");
  let expiry = $state<Expiry | null>(null);
  let vapidKey = $state<string | null>(null);
  // The server's bundle when this page loaded (not reactive: only compared).
  let build: string | undefined;
  // True once a snapshot has arrived, so the agents are the server's and not the empty start.
  let loaded = $state(false);
  let fixOpen = $state(false);
  // The server keeps the usage log and takes feedback.
  let logs = $state(false);
  // The Shipped feed's host; null hides the Shipped tab (no --shipped-feed).
  let shippedHost = $state<string | null>(null);
  // The Shipped tab's "From … · updated …" line, for the header's status row.
  let shippedLine = $state("");
  // A snapshot has arrived on the current socket (watches go out only then).
  let connected = $state(false);
  // The link as the socket reports it, and when the last frame came.
  let link = $state<Link>({ state: "connecting", retryAt: null });
  let lastUpdate = $state<number | null>(null);
  let now = $state(Date.now());
  let route = $state(parseRoute(location.hash));
  // Only the open agent's detail and screen are kept; they stay while disconnected.
  let detail = $state<Detail | null>(null);
  let output = $state<{ pane_id: string; text: string } | null>(null);

  const list = $derived(sections(agents));
  const count = $derived(Object.keys(agents).length);
  const paneId = $derived(route.view === "agent" ? route.paneId : null);
  // The list's tab: Shipped only while the server has a feed.
  const shippedTab = $derived(route.view === "shipped" && shippedHost !== null);
  const workspaceRows = $derived(workspaceList(workspaces));
  $effect(() => {
    const ws = paneId ? agents[paneId]?.workspace_id : undefined;
    if (ws) lastWorkspace = ws;
  });

  function onMessage(msg: ServerMessage) {
    now = Date.now();
    lastUpdate = now;
    switch (msg.type) {
      case "snapshot":
        // The server was updated while this page stayed open (an installed
        // app lives on in the background): load the new bundle.
        if (build && msg.build && msg.build !== build) {
          location.reload();
          return;
        }
        build = msg.build ?? build;
        agents = fromSnapshot(msg);
        lined = msg.queue ?? [];
        workspaces = Object.fromEntries((msg.workspaces ?? []).map((w) => [w.workspace_id, w]));
        startKinds = msg.start_kinds ?? [];
        starts = msg.starts ?? [];
        host = msg.host;
        role = msg.role;
        expiry = msg.expiry;
        vapidKey = msg.push?.vapid_public_key || null;
        loaded = true;
        connected = true;
        logs = msg.usage === true;
        shippedHost = msg.shipped || null;
        usage.enable(logs);
        if (logs) void outbox.flush(socket.request);
        break;
      case "patch":
        agents = applyPatch(agents, msg);
        if (msg.queue !== undefined) lined = msg.queue ?? [];
        if (msg.starts !== undefined) starts = msg.starts ?? [];
        if (msg.workspaces) {
          const next = { ...workspaces };
          for (const [id, w] of Object.entries(msg.workspaces)) {
            if (w === null) delete next[id];
            else next[id] = w;
          }
          workspaces = next;
        }
        // An absent field is unchanged; a null expiry clears the banner.
        if (msg.role !== undefined) role = msg.role;
        if (msg.expiry !== undefined) expiry = msg.expiry;
        break;
      // Frames for a pane just left can arrive after its unwatch.
      case "detail":
        // Tolerate a server that omits or nulls the optional parts.
        if (msg.pane_id === paneId)
          detail = { ...msg, steps: msg.steps ?? [], context_pct: msg.context_pct ?? null, pr: msg.pr ?? null };
        break;
      case "output":
        if (msg.pane_id === paneId) output = msg;
        break;
    }
  }

  // The usage log (lib/usage.ts): where it sends, and the screen it stamps each
  // event with. Untracked: an effect that records isn't about the agents.
  usage.connect(
    (events) => connected && socket.report({ type: "usage", events }),
    () =>
      untrack(() => {
        const agent = paneId ? agents[paneId] : undefined;
        return { view: route.view, ...(paneId ? { pane: paneId } : {}), ...(agent ? { status: agent.status } : {}) };
      }),
    storage(),
  );
  function storage(): Storage | null {
    try {
      return localStorage;
    } catch {
      return null; // blocked
    }
  }

  // The last list stays on screen while disconnected.
  const socket = usage.wrap(
    connect({
      onMessage,
      onDown: () => (connected = false),
      onLink: (l) => {
        if (l.state !== link.state) usage.record("link", { state: l.state, ms: Math.round(performance.now()) });
        link = l;
      },
    }),
  );
  $effect(() => () => socket.close());

  // Back in view, or back online: reconnect now (a fresh socket after a long time away,
  // since the phone may have killed the old one silently), not after a backoff.
  $effect(() => {
    let hiddenAt: number | null = document.visibilityState === "hidden" ? Date.now() : null;
    const onVisibility = () => {
      if (document.visibilityState === "hidden") {
        hiddenAt = Date.now();
        return;
      }
      const away = hiddenAt === null ? 0 : Date.now() - hiddenAt;
      hiddenAt = null;
      socket.resume(away);
    };
    const onOnline = () => socket.resume();
    const onOffline = () => socket.offline();
    document.addEventListener("visibilitychange", onVisibility);
    addEventListener("online", onOnline);
    addEventListener("offline", onOffline);
    return () => {
      document.removeEventListener("visibilitychange", onVisibility);
      removeEventListener("online", onOnline);
      removeEventListener("offline", onOffline);
    };
  });

  // Notes written in the app, kept here until the server has them.
  const outbox = new Outbox(storage());
  // A notification's tap opens a marked link; the mark is noted and taken off.
  function noteTapped() {
    const hash = takeTapped(location.hash);
    if (hash === null) return;
    history.replaceState(null, "", hash);
    usage.record("from_notification");
  }
  // How this start went, for the log: when the app ran (ms from the tap),
  // when the page's first byte came, how many bytes came over the network
  // (0: from the phone) and whether the service worker served it.
  function startTiming() {
    const nav = performance.getEntriesByType("navigation")[0] as PerformanceNavigationTiming | undefined;
    return {
      ms: Math.round(performance.now()),
      worker: !!navigator.serviceWorker?.controller,
      ...(nav ? { first_byte_ms: Math.round(nav.responseStart), bytes: nav.transferSize } : {}),
    };
  }

  // The service worker kept a new build (sw.ts): load it now, or once the
  // page is hidden if a field is in use, so no typing is lost.
  $effect(() => {
    if (!("serviceWorker" in navigator)) return;
    let pending = false;
    const typing = () => document.activeElement instanceof HTMLInputElement || document.activeElement instanceof HTMLTextAreaElement;
    const onMessage = (e: MessageEvent) => {
      if ((e.data as { type?: string } | null)?.type !== "new-build") return;
      usage.record("new_build", { typing: typing() });
      if (typing()) pending = true;
      else {
        usage.leave();
        location.reload();
      }
    };
    const onHidden = () => {
      if (pending && document.visibilityState === "hidden") location.reload();
    };
    navigator.serviceWorker.addEventListener("message", onMessage);
    document.addEventListener("visibilitychange", onHidden);
    return () => {
      navigator.serviceWorker.removeEventListener("message", onMessage);
      document.removeEventListener("visibilitychange", onHidden);
    };
  });

  // Every tap, field and trip away, noted in one place.
  $effect(() => {
    let since = Date.now();
    usage.record("opened", { width: innerWidth, height: innerHeight, ...startTiming() });
    noteTapped();
    const onClick = (e: MouseEvent) => usage.tap(e.target);
    const onInput = (e: Event) => usage.typed(e.target);
    const onLeave = () => usage.doneTyping(false);
    const onVisible = () => {
      const hidden = document.visibilityState === "hidden";
      if (hidden) usage.doneTyping(false);
      usage.record(hidden ? "hidden" : "shown", { secs: Math.round((Date.now() - since) / 1000) });
      since = Date.now();
      if (hidden) usage.leave(); // the phone soon cuts a hidden page's socket, and may close it
    };
    const onPageHide = () => usage.leave();
    document.addEventListener("click", onClick, true);
    document.addEventListener("input", onInput, true);
    document.addEventListener("focusout", onLeave, true);
    document.addEventListener("visibilitychange", onVisible);
    addEventListener("pagehide", onPageHide);
    return () => {
      removeEventListener("pagehide", onPageHide);
      document.removeEventListener("click", onClick, true);
      document.removeEventListener("input", onInput, true);
      document.removeEventListener("focusout", onLeave, true);
      document.removeEventListener("visibilitychange", onVisible);
    };
  });
  $effect(() => {
    void route;
    usage.screen();
  });

  // What goes with a note: the screen as it is now, its words, and the way here.
  function capture() {
    const where = usage.where();
    const agent = paneId ? agents[paneId] : undefined;
    const words = (el: HTMLElement | null, max: number) => el?.innerText.trim().slice(0, max) ?? "";
    const top = usage.top();
    return {
      about: aboutWords(where, agent?.name ?? null),
      context: {
        ...where,
        ...(agent ? { agent: agent.agent, name: agent.name } : {}),
        link: link.state,
        ...(build ? { build } : {}),
        size: `${innerWidth}x${innerHeight}`,
        // What's on top first: the page under it can be long.
        ...(top ? { top_text: words(top, 4000) } : {}),
        page_text: words(document.getElementById("app"), top ? 2000 : 6000),
        before: usage.recent(30),
      },
    };
  }
  async function saveFeedback(text: string, context: Record<string, unknown>): Promise<boolean> {
    outbox.add({ id: crypto.randomUUID(), at: new Date().toISOString(), text, context });
    await outbox.flush(socket.request);
    return outbox.waiting === 0;
  }

  $effect(() => {
    const onHash = () => {
      noteTapped();
      route = parseRoute(location.hash);
    };
    addEventListener("hashchange", onHash);
    return () => removeEventListener("hashchange", onHash);
  });

  // Watch the open agent; re-runs on every (re)connect, since the server forgets watches with the socket.
  $effect(() => {
    if (!paneId || !connected) return;
    const id = paneId;
    socket.watch({ type: "watch", pane_id: id });
    return () => socket.watch({ type: "unwatch", pane_id: id });
  });

  // Close the alerts that no longer hold, e.g. a blocked agent answered on the desktop.
  // Runs on open (the first snapshot) and whenever the agents change.
  $effect(() => {
    if (!loaded || !("serviceWorker" in navigator)) return;
    const current = agents;
    navigator.serviceWorker
      .getRegistration("/")
      .then(async (reg) => {
        if (!reg) return;
        for (const n of staleNotifications(await reg.getNotifications(), current)) n.close();
      })
      .catch((err) => console.error("pocketewe: notifications", err));
  });

  // The clock for ages; every second while the link isn't live, so "last update"
  // and "trying again in" count.
  const live = $derived(link.state === "live");
  $effect(() => {
    const tick = setInterval(() => (now = Date.now()), live ? 15000 : 1000);
    return () => clearInterval(tick);
  });
</script>

{#if paneId}
  {#key paneId}
    <AgentView
      {paneId}
      {agents}
      detail={detail?.pane_id === paneId ? detail : null}
      output={output?.pane_id === paneId ? output.text : null}
      {connected}
      {link}
      {lastUpdate}
      onretry={() => socket.retry()}
      {loaded}
      {now}
      {socket}
      lined={agentItems(lined, paneId)}
      reader={role === "reader"}
    />
  {/key}
{:else if route.view === "settings"}
  <Settings {socket} {connected} {vapidKey} />
{:else if route.view === "new"}
  <NewTask
    {socket}
    {loaded}
    reader={role === "reader"}
    {agents}
    workspaces={workspaceRows}
    kinds={startKinds}
    {starts}
    {lastWorkspace}
  />
{:else}
  <main>
    <header>
      <div class="actions">
        <a href={SETTINGS_HASH} class="settings">Settings</a>
        {#if shippedHost}
          <nav class="switch" aria-label="View">
            <a href={LIST_HASH} aria-current={shippedTab ? undefined : "page"}>Agents</a>
            <a href={SHIPPED_HASH} aria-current={shippedTab ? "page" : undefined}>Shipped</a>
          </nav>
        {/if}
        <!-- Select (several agents) comes with that feature; until then the + stands alone. -->
        {#if !shippedTab && loaded && role === "controller" && startKinds.length}
          <a href={NEW_HASH} class="new" aria-label="New agent">
            <svg width="20" height="20" viewBox="0 0 20 20" aria-hidden="true"><path d="M10 3.5v13M3.5 10h13" stroke="#e6fb04" stroke-width="2" fill="none" stroke-linecap="round"></path></svg>
          </a>
        {:else}
          <span class="new" aria-hidden="true"></span>
        {/if}
      </div>
      <h1>{shippedTab ? "Shipped" : "Agents"}</h1>
      {#if shippedTab}
        <div class="status">{shippedLine}</div>
      {:else}
        <div class="status">
          <span class={["dot", link.state]}></span>
          <span class="status-words">
            {#if link.state === "live"}
              Connected to {host} · {count} {count === 1 ? "agent" : "agents"}
            {:else}
              {@const w = linkWords(link.state, link.retryAt, lastUpdate, now)}
              <span>{w.title}</span>
              {#if w.detail}<span class="status-detail">{w.detail}</span>{/if}
            {/if}
          </span>
          {#if link.state === "down" || link.state === "offline"}
            <button type="button" class="retry" onclick={() => socket.retry()}>Retry</button>
          {/if}
        </div>
      {/if}
    </header>

    {#if expiry}
      <div role="status" class="expiry">
        <svg class="clock" width="20" height="20" viewBox="0 0 20 20" aria-hidden="true"><circle cx="10" cy="10" r="8.5" stroke="#ff9f0a" stroke-width="1.6" fill="none"></circle><path d="M10 5.5v5l3 2" stroke="#ff9f0a" stroke-width="1.6" fill="none" stroke-linecap="round"></path></svg>
        <div class="expiry-text">
          <span class="expiry-title">{expiryTitle(expiry.days_left)}</span>
          <span class="expiry-body">{expiryBody(expiry.days_left, host)}</span>
          <button type="button" class="fix" onclick={() => (fixOpen = true)}>How to fix</button>
        </div>
      </div>
    {/if}

    {#if shippedTab && shippedHost}
      <Shipped host={shippedHost} {now} bind:line={shippedLine} />
    {:else}
      {#each list as section (section.key)}
        <section aria-label={section.title}>
          <h2 class={section.key}>{section.title}<span class="count">{section.rows.length}</span></h2>
          <div class="group">
            {#each section.rows as agent (agent.pane_id)}
              <AgentRow {agent} {now} lined={waitingCount(lined, agent.pane_id)} />
            {/each}
          </div>
        </section>
      {/each}
    {/if}
  </main>
  {#if fixOpen}
    <ExpirySheet ondone={() => (fixOpen = false)} />
  {/if}
{/if}

{#if logs}
  <Feedback {capture} onsave={saveFeedback} />
{/if}

<style>
  main {
    min-height: 100dvh;
    box-sizing: border-box;
    padding: 0 16px 32px;
  }
  /* The top row and the title sit where Settings and the agent view put
     their back link and title (8px and 58px down), so nothing jumps. */
  header {
    padding: 8px 4px 14px;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .actions {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }
  /* [Agents | Shipped]: two links in one track, the current one lit. 44px
     to tap; the track is 32px, as iOS draws a segmented control. It sits
     against the +, leaving the Feedback button its place after Settings. */
  .switch {
    margin-left: auto;
    display: flex;
    padding: 2px;
    border-radius: 9px;
    background: #1c1c1e;
  }
  .switch a {
    min-width: 76px;
    min-height: 44px;
    margin: -6px 0;
    display: flex;
    align-items: center;
    justify-content: center;
    font-size: 14px;
    font-weight: 600;
    color: #a1a1a6;
    text-decoration: none;
    position: relative;
    z-index: 0;
  }
  .switch a::before {
    content: "";
    position: absolute;
    z-index: -1;
    inset: 6px 0;
    border-radius: 7px;
  }
  .switch a[aria-current="page"] {
    color: #f5f5f7;
  }
  .switch a[aria-current="page"]::before {
    background: #3a3a3c;
  }
  /* The same type, size and colour as the back links on the other screens. */
  .settings {
    min-height: 44px;
    display: flex;
    align-items: center;
    padding: 0 4px;
    margin: 0;
    border: 0;
    background: none;
    font: inherit;
    font-size: 16px;
    font-weight: 500;
    color: #e6fb04;
    cursor: pointer;
  }
  .settings:hover {
    color: #e6fb04;
  }
  .new {
    width: 44px;
    height: 44px;
    display: flex;
    align-items: center;
    justify-content: center;
  }
  h1 {
    margin: 2px 0 0;
    font-size: 34px;
    font-weight: 700;
    letter-spacing: -0.02em;
  }
  .status {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 14px;
    color: #a1a1a6;
  }
  .dot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: #8e8e93;
  }
  .dot.live {
    background: #30d158;
  }
  .dot.slow,
  .dot.connecting {
    background: #ff9f0a;
  }
  .dot.down,
  .dot.offline {
    background: #ff453a;
  }
  .status-words {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .status-detail {
    font-size: 13px;
    color: #8e8e93;
  }
  .retry {
    margin-left: auto;
    min-height: 36px;
    padding: 0 14px;
    border: 0;
    border-radius: 18px;
    background: #2c2c2e;
    color: #e6fb04;
    font-family: Inter, sans-serif;
    font-size: 14px;
    font-weight: 600;
    cursor: pointer;
  }
  .expiry {
    margin: 4px 0 18px;
    background: #1c1c1e;
    border-radius: 14px;
    padding: 14px;
    display: flex;
    gap: 12px;
    align-items: flex-start;
  }
  .clock {
    flex: 0 0 auto;
    margin-top: 1px;
  }
  .expiry-text {
    flex: 1;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .expiry-title {
    font-size: 15px;
    font-weight: 600;
  }
  .expiry-body {
    font-size: 14px;
    line-height: 1.4;
    color: #a1a1a6;
  }
  /* The mockup's "How to fix" is text; as a button it keeps the same type.
     It is 44px tall to tap (SPEC UX 6); the negative margins keep the text
     where the mockup has it (19px line, 4px above it). */
  .fix {
    align-self: flex-start;
    min-height: 44px;
    display: flex;
    align-items: center;
    margin: -8.5px 0 -12.5px;
    padding: 0;
    border: 0;
    background: none;
    font-family: inherit;
    font-size: 15px;
    font-weight: 500;
    color: #e6fb04;
    cursor: pointer;
  }
  section {
    margin-bottom: 26px;
  }
  h2 {
    margin: 0 4px 8px;
    font-size: 15px;
    font-weight: 600;
    color: #f5f5f7;
    display: flex;
    align-items: center;
    gap: 8px;
  }
  h2.needs {
    color: #ff9f0a;
  }
  .count {
    font-size: 13px;
    font-weight: 500;
    color: #8e8e93;
  }
  .group {
    background: #1c1c1e;
    border-radius: 14px;
    overflow: hidden;
  }
</style>
