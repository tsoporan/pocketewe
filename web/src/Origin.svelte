<script lang="ts">
  // Where a decision came from: your prompt, the workflow, the agent that asks
  // and its task, then why in its own words. Shown over the answer sheet, so
  // that a tap there is never blind. It says so when it isn't known who asks.
  import LastMessage from "./LastMessage.svelte";
  import type { Asker } from "./lib/protocol";
  import { askedAt, groupLine, unknownAsker } from "./lib/words";

  let { asker, now }: { asker: Asker; now: number } = $props();

  const agents = $derived(asker.agents ?? []);
  const unsure = $derived(asker.evidence === "ambiguous");
  const unknown = $derived(unknownAsker(asker));
  const about = $derived(asker.why ? "" : (asker.about ?? ""));
  // How deep each step of the chain is drawn.
  const groupDepth = $derived(asker.you ? 1 : 0);
  const agentDepth = $derived(groupDepth + (asker.group ? 1 : 0));
  let wholePrompt = $state(false);
</script>

{#snippet branch(depth: number)}
  {#if depth > 0}
    <svg class="branch" width="12" height="20" viewBox="0 0 12 20" aria-hidden="true"><path d="M1 0v12h10" stroke="#48484a" stroke-width="1.4" fill="none"></path></svg>
  {/if}
{/snippet}

{#if asker.you || agents.length > 0 || unknown}
  <section aria-label="Where it came from" class="card chain">
    {#if asker.you}
      <div class="step">
        <span class="badge">You</span>
        <div class="words">
          <button type="button" class={["prompt", !wholePrompt && "cut"]} aria-expanded={wholePrompt} onclick={() => (wholePrompt = !wholePrompt)}>{asker.you}</button>
          {#if asker.you_at}
            <span class="sub">You asked · {askedAt(asker.you_at, now)}</span>
          {/if}
        </div>
      </div>
    {/if}
    {#if asker.group}
      <div class="step" style:padding-left="{groupDepth * 18}px">
        {@render branch(groupDepth)}
        <div class="words">
          <span class="what"><b>Workflow {asker.group.name}</b>{asker.group.phase ? ` · ${asker.group.phase}` : ""}</span>
          <span class="sub">{groupLine(asker.group)}</span>
        </div>
      </div>
    {/if}
    {#if unsure}
      <p class="unsure">They ask for the same thing, so it can't be told which one this is.</p>
    {:else if unknown}
      <p class="unsure">{unknown}</p>
    {/if}
    {#each agents as a, i (i)}
      <div class="step" style:padding-left="{agentDepth * 18}px">
        {@render branch(agentDepth)}
        <div class="words">
          <span class="what"><span class="dot"></span><b>{a.name}</b> <span class="asking">{unsure ? "may be asking" : "asks"}</span></span>
          {#if a.task}<span class="sub task">Its task: {a.task}</span>{/if}
        </div>
      </div>
    {/each}
    {#if asker.main}
      <div class="step" style:padding-left="{agentDepth * 18}px">
        {@render branch(agentDepth)}
        <span class="what"><span class="dot"></span><b>The main agent</b> <span class="asking">asks</span></span>
      </div>
    {/if}
  </section>
{/if}

{#if asker.why}
  <section aria-label="Why it asks" class="card">
    <span class="label">WHY, IN ITS WORDS</span>
    <LastMessage text={asker.why} plain={false} />
  </section>
{:else}
  {#if about}
    <section aria-label="What it's for" class="card">
      <span class="label">WHAT IT'S FOR</span>
      <p class="about">{about}</p>
    </section>
  {/if}
  {#if asker.said}
    <section aria-label="What it said last" class="card">
      <span class="label">LAST SAID, BEFORE THIS</span>
      <LastMessage text={asker.said} plain={false} />
    </section>
  {/if}
{/if}

<style>
  .card {
    background: #1c1c1e;
    border-radius: 16px;
    padding: 12px 14px;
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .chain {
    gap: 10px;
  }
  .step {
    display: flex;
    gap: 10px;
  }
  .badge {
    flex: none;
    width: 28px;
    height: 28px;
    border-radius: 50%;
    background: #2c2c2e;
    color: #e6fb04;
    font-size: 10px;
    font-weight: 700;
    display: flex;
    align-items: center;
    justify-content: center;
  }
  .branch {
    flex: none;
  }
  .words {
    min-width: 0;
    flex: 1;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .prompt {
    all: unset;
    cursor: pointer;
    font-size: 15px;
    line-height: 1.35;
    overflow-wrap: anywhere;
  }
  .prompt:focus-visible {
    outline: 2px solid #e6fb04;
    outline-offset: 2px;
    border-radius: 4px;
  }
  .prompt.cut,
  .task {
    display: -webkit-box;
    -webkit-box-orient: vertical;
    line-clamp: 2;
    -webkit-line-clamp: 2;
    overflow: hidden;
  }
  .what {
    font-size: 15px;
    line-height: 1.35;
    overflow-wrap: anywhere;
  }
  .what b {
    font-weight: 600;
  }
  .dot {
    display: inline-block;
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: #ff9f0a;
    margin-right: 6px;
    vertical-align: middle;
  }
  .asking {
    font-size: 13px;
    color: #ff9f0a;
  }
  .sub {
    font-size: 13px;
    line-height: 1.35;
    color: #a1a1a6;
    overflow-wrap: anywhere;
  }
  .label {
    font-size: 12px;
    font-weight: 600;
    letter-spacing: 0.04em;
    color: #a1a1a6;
  }
  .unsure,
  .about {
    margin: 0;
    font-size: 15px;
    line-height: 1.4;
    overflow-wrap: anywhere;
  }
  .unsure {
    font-size: 13px;
    color: #ffb340;
  }
</style>
