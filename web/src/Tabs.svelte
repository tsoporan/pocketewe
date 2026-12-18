<script lang="ts">
  // The top row of the three tab screens, [Agents | Shipped | ⚙]: the same
  // place on each, so switching moves nothing. Shipped only with a feed. Its
  // left end is the Feedback button's (Feedback.svelte); the right end is
  // the screen's action, the list's +, or an empty space of the same size.
  import type { Snippet } from "svelte";
  import { LIST_HASH, SETTINGS_HASH, SHIPPED_HASH } from "./lib/route";

  let {
    current,
    shipped,
    action,
  }: {
    current: "agents" | "shipped" | "settings";
    shipped: boolean;
    action?: Snippet;
  } = $props();

  const here = (tab: typeof current) => (tab === current ? "page" : undefined);
</script>

<div class="actions">
  <span class="lead" aria-hidden="true"></span>
  <nav class="switch" aria-label="View">
    <a href={LIST_HASH} aria-current={here("agents")}>Agents</a>
    {#if shipped}
      <a href={SHIPPED_HASH} aria-current={here("shipped")}>Shipped</a>
    {/if}
    <a href={SETTINGS_HASH} class="gear" aria-current={here("settings")} aria-label="Settings" title="Settings">
      <svg width="20" height="20" viewBox="0 0 24 24" aria-hidden="true">
        <path
          d="M10.3 3.2h3.4l.5 2.4a7 7 0 0 1 1.7 1l2.3-.8 1.7 2.9-1.8 1.6a7 7 0 0 1 0 2l1.8 1.6-1.7 2.9-2.3-.8a7 7 0 0 1-1.7 1l-.5 2.4h-3.4l-.5-2.4a7 7 0 0 1-1.7-1l-2.3.8-1.7-2.9 1.8-1.6a7 7 0 0 1 0-2L4.3 9.7 6 6.8l2.3.8a7 7 0 0 1 1.7-1z"
          stroke="currentColor"
          stroke-width="1.6"
          fill="none"
          stroke-linejoin="round"
        ></path>
        <circle cx="12" cy="12" r="2.8" stroke="currentColor" stroke-width="1.6" fill="none"></circle>
      </svg>
    </a>
  </nav>
  {#if action}
    {@render action()}
  {:else}
    <span class="spot" aria-hidden="true"></span>
  {/if}
</div>

<style>
  .actions {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  /* The Feedback button's place (it is fixed, over this). */
  .lead,
  .spot {
    width: 44px;
    height: 44px;
    flex: none;
  }
  /* One track, the current tab lit, centred between the Feedback button and
     the action. 44px to tap; the track is 32px, as iOS draws a segmented
     control. */
  .switch {
    margin: 0 auto;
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
  .switch a.gear {
    min-width: 52px;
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
</style>
