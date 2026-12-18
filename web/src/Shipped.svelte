<script lang="ts">
  // The Shipped tab: what the owner merged, from the --shipped-feed the
  // server reads, by period, grouped as the feed groups it, and its standup
  // to copy. The Agents list's idiom: section headings over inset groups.
  import { fetchShipped, fromLine, itemTime, pickPeriod, spansDays, toneOf, type ShippedFeed } from "./lib/shipped";

  /** host: the feed's, from the snapshot. now: the list's clock. line: "From … · updated …", for the header. */
  let { host, now, line = $bindable("") }: { host: string; now: number; line?: string } = $props();

  let feed = $state<ShippedFeed | null>(null);
  let failure = $state<string | null>(null);
  let loading = $state(true);
  let chosen = $state<string | null>(null);
  let copied = $state<"idle" | "done" | "failed">("idle");

  const period = $derived(feed ? pickPeriod(feed.periods, chosen) : null);
  const withDay = $derived(period ? spansDays(period.key) : false);
  $effect(() => {
    line = feed ? fromLine(host, feed.fetched, now) : `From ${host}`;
  });

  async function load() {
    loading = true;
    const res = await fetchShipped();
    loading = false;
    if (res.ok) {
      feed = res.feed;
      failure = null;
    } else {
      // A feed already on screen stays, under the message.
      failure = res.message;
    }
  }

  // On open, and back in view: the feed may have moved on while the phone slept.
  $effect(() => {
    void load();
    const onVisible = () => {
      if (document.visibilityState === "visible") void load();
    };
    document.addEventListener("visibilitychange", onVisible);
    return () => document.removeEventListener("visibilitychange", onVisible);
  });

  let copiedTimer: ReturnType<typeof setTimeout> | undefined;
  async function copyStandup() {
    if (!feed) return;
    try {
      await navigator.clipboard.writeText(feed.standup);
      copied = "done";
    } catch {
      copied = "failed";
    }
    clearTimeout(copiedTimer);
    copiedTimer = setTimeout(() => (copied = "idle"), 2500);
  }
  $effect(() => () => clearTimeout(copiedTimer));
</script>

{#if failure || (feed && feed.error)}
  <div role="status" class="notice">
    <svg class="warn" width="20" height="20" viewBox="0 0 20 20" aria-hidden="true"><circle cx="10" cy="10" r="8.5" stroke="#ff9f0a" stroke-width="1.6" fill="none"></circle><path d="M10 5.5v5.5" stroke="#ff9f0a" stroke-width="1.8" stroke-linecap="round"></path><circle cx="10" cy="14" r="1.1" fill="#ff9f0a"></circle></svg>
    <div class="notice-text">
      <span class="notice-title">{failure ?? feed?.error}</span>
      {#if feed && failure}
        <span class="notice-body">Showing what was read last.</span>
      {/if}
      <button type="button" class="retry" onclick={() => void load()} disabled={loading}>{loading ? "Trying…" : "Try again"}</button>
    </div>
  </div>
{/if}

{#if !feed}
  {#if loading && !failure}
    <p class="quiet">Reading the feed…</p>
  {/if}
{:else if period}
  <div class="chips" role="tablist" aria-label="Period">
    {#each feed.periods as p (p.key)}
      <button type="button" role="tab" class="chip" aria-selected={p.key === period.key} onclick={() => (chosen = p.key)}>
        {p.label}<span class="chip-count">{p.count}</span>
      </button>
    {/each}
  </div>

  {#if period.groups.length === 0}
    <div class="group empty">Nothing merged {period.key === "today" ? "yet today" : period.key === "yesterday" ? "yesterday" : "in this period"}.</div>
  {/if}

  {#each period.groups as g, i (i)}
    <section aria-label={g.title}>
      <h2 class={toneOf(g.tone)}>
        <span class="title">{g.title}</span>
        {#if g.note}<span class="count">{g.note}</span>{/if}
      </h2>
      <div class="group">
        {#each g.items as item (item.ref + item.at)}
          {#if item.url}
            <a class="row" href={item.url} target="_blank" rel="noopener noreferrer">
              {@render row(item)}
            </a>
          {:else}
            <div class="row">{@render row(item)}</div>
          {/if}
        {/each}
      </div>
    </section>
  {/each}

  {#if feed.standup}
    <button type="button" class={["copy", copied]} onclick={copyStandup}>
      {copied === "done" ? "Copied the standup" : copied === "failed" ? "Couldn't copy; try again" : "Copy standup"}
    </button>
  {/if}
{/if}

{#snippet row(item: { title: string; ref: string; at: string; note: string })}
  <span class="text">
    <span class="name">{item.title}</span>
    <span class="line"><span class="ref">{item.ref}</span>{#if item.note}{" · "}{item.note}{/if}</span>
  </span>
  <span class="age">{itemTime(item.at, withDay)}</span>
{/snippet}

<style>
  .quiet {
    margin: 8px 4px;
    font-size: 15px;
    color: #8e8e93;
  }
  .notice {
    margin: 0 0 18px;
    background: #1c1c1e;
    border-radius: 14px;
    padding: 14px;
    display: flex;
    gap: 12px;
    align-items: flex-start;
  }
  .warn {
    flex: 0 0 auto;
    margin-top: 1px;
  }
  .notice-text {
    flex: 1;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .notice-title {
    font-size: 15px;
    font-weight: 600;
    line-height: 1.35;
  }
  .notice-body {
    font-size: 14px;
    line-height: 1.4;
    color: #a1a1a6;
  }
  /* "How to fix"'s look: accent text, 44px to tap. */
  .retry {
    align-self: flex-start;
    min-height: 44px;
    margin: -6px 0 -12px;
    padding: 0;
    border: 0;
    background: none;
    font-family: inherit;
    font-size: 15px;
    font-weight: 500;
    color: #e6fb04;
    cursor: pointer;
  }
  .retry:disabled {
    color: #8e8e93;
  }
  .chips {
    display: flex;
    gap: 8px;
    margin: 0 0 20px;
  }
  .chip {
    flex: 1;
    min-height: 44px;
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 6px;
    border: 0;
    border-radius: 22px;
    background: #1c1c1e;
    color: #f5f5f7;
    font-family: inherit;
    font-size: 15px;
    font-weight: 600;
    cursor: pointer;
  }
  .chip[aria-selected="true"] {
    background: #e6fb04;
    color: #000;
  }
  .chip-count {
    font-weight: 500;
    color: #8e8e93;
  }
  .chip[aria-selected="true"] .chip-count {
    color: #3a3a3c;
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
    align-items: baseline;
    gap: 8px;
  }
  h2 .title {
    min-width: 0;
  }
  h2.reviewed {
    color: #7fd9ff;
  }
  h2.kind {
    color: #d1d1d6;
  }
  .count {
    flex: 0 0 auto;
    font-size: 13px;
    font-weight: 500;
    color: #8e8e93;
  }
  .group {
    background: #1c1c1e;
    border-radius: 14px;
    overflow: hidden;
  }
  .group.empty {
    padding: 16px 14px;
    margin-bottom: 26px;
    font-size: 15px;
    color: #8e8e93;
  }
  .row {
    display: flex;
    align-items: center;
    gap: 12px;
    min-height: 60px;
    padding: 10px 14px;
    box-sizing: border-box;
    border-top: 0.5px solid #38383a;
    color: inherit;
    text-decoration: none;
  }
  .row:first-child {
    border-top: 0;
  }
  .text {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 3px;
  }
  .name {
    font-size: 15px;
    font-weight: 600;
    line-height: 1.3;
  }
  .line {
    font-size: 13px;
    line-height: 1.3;
    color: #a1a1a6;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .ref {
    font-family: "JetBrains Mono", monospace;
    font-size: 12px;
  }
  .age {
    flex: 0 0 auto;
    align-self: flex-start;
    margin-top: 2px;
    font-size: 13px;
    color: #8e8e93;
  }
  .copy {
    width: 100%;
    min-height: 50px;
    margin: 4px 0 8px;
    border: 0;
    border-radius: 14px;
    background: #e6fb04;
    color: #000;
    font-family: inherit;
    font-size: 16px;
    font-weight: 600;
    cursor: pointer;
  }
  .copy.done {
    background: #30d158;
  }
  .copy.failed {
    background: #2c2c2e;
    color: #ff9f0a;
  }
</style>
