<script lang="ts">
  // The Feedback button, in the same place on every screen and above every
  // sheet, and the sheet it opens (--usage-log). What was on screen is read
  // when the button is tapped, so the note is about that, whatever happens
  // while it's being written.
  let {
    capture,
    onsave,
    onTabs,
  }: {
    /** Reads the screen: the line that names it, and what goes with the note. */
    capture: () => { about: string; context: Record<string, unknown> };
    /** Keeps the note; true when it went to the server at once. */
    onsave: (text: string, context: Record<string, unknown>) => Promise<boolean>;
    /** On a tab screen (Agents, Shipped, Settings): the left end of the tab row, which has no back link. */
    onTabs: boolean;
  } = $props();

  let seen = $state<{ about: string; context: Record<string, unknown> } | null>(null);
  // Closing the sheet keeps what was typed for the next time.
  let text = $state("");
  let saved = $state<string | null>(null);
  let savedTimer: ReturnType<typeof setTimeout> | undefined;
  let button = $state<HTMLButtonElement | null>(null);

  function open() {
    saved = null;
    seen = capture();
  }
  function close() {
    seen = null;
    button?.focus();
  }
  async function save(e: SubmitEvent) {
    e.preventDefault();
    const note = text.trim();
    if (!note || !seen) return;
    const { context } = seen;
    text = "";
    close();
    const went = await onsave(note, context);
    saved = went ? "Feedback saved" : "Kept on this phone until it’s connected";
    clearTimeout(savedTimer);
    savedTimer = setTimeout(() => (saved = null), 3000);
  }
  function onKeydown(e: KeyboardEvent) {
    if (e.key !== "Escape") return;
    e.stopPropagation(); // it closes this sheet, not what is under it
    close();
  }
</script>

<div data-feedback>
  <button type="button" class={["open", onTabs && "tabs"]} aria-label="Give feedback on this screen" bind:this={button} onclick={open}>
    <svg width="18" height="18" viewBox="0 0 18 18" aria-hidden="true"><path d="M3.5 3h11A1.5 1.5 0 0 1 16 4.5v7a1.5 1.5 0 0 1-1.5 1.5H9l-3.5 3v-3h-2A1.5 1.5 0 0 1 2 11.5v-7A1.5 1.5 0 0 1 3.5 3z" stroke="#a1a1a6" stroke-width="1.5" fill="none" stroke-linejoin="round"></path><path d="M9 5.5v5M6.5 8h5" stroke="#a1a1a6" stroke-width="1.5" stroke-linecap="round"></path></svg>
  </button>
  {#if saved}
    <p class="saved" role="status">{saved}</p>
  {/if}
  {#if seen}
    <button type="button" class="backdrop" aria-label="Close feedback" onclick={close}></button>
    <div class="sheet" role="dialog" aria-modal="true" aria-labelledby="feedback-title" tabindex="-1" onkeydown={onKeydown}>
      <form onsubmit={save}>
        <div class="words">
          <h2 id="feedback-title">Feedback</h2>
          <p>{seen.about}</p>
        </div>
        <textarea
          aria-label="Feedback"
          rows="4"
          maxlength="2000"
          placeholder="What’s wrong, missing or good here?"
          bind:value={text}
          {@attach (node) => node.focus()}
        ></textarea>
        <p class="with">This screen and your last taps are saved with it, on your computer only.</p>
        <div class="pair">
          <button type="button" class="cancel" onclick={close}>Cancel</button>
          <button type="submit" class="save" disabled={!text.trim()}>Save</button>
        </div>
      </form>
    </div>
  {/if}
</div>

<style>
  /* Between a screen's back link and its actions: free on every screen, the
     terminal's included. On the tab screens, which have no back link, the
     left end of the tab row (Tabs.svelte keeps it free). Its own ground
     keeps it clear over a scrolled list. */
  .open {
    position: fixed;
    top: 8px;
    left: 106px;
    z-index: 20;
    width: 44px;
    height: 44px;
    padding: 0;
    border: 0;
    border-radius: 50%;
    background: rgba(0, 0, 0, 0.6);
    display: flex;
    align-items: center;
    justify-content: center;
    cursor: pointer;
  }
  .open.tabs {
    left: 20px;
  }
  .saved {
    position: fixed;
    top: 58px;
    left: 50%;
    transform: translateX(-50%);
    z-index: 20;
    margin: 0;
    padding: 10px 16px;
    border-radius: 99px;
    background: #2c2c2e;
    font-size: 14px;
    font-weight: 500;
    white-space: nowrap;
  }
  .backdrop {
    position: fixed;
    inset: 0;
    z-index: 21;
    border: 0;
    background: rgba(0, 0, 0, 0.55);
  }
  .sheet {
    position: fixed;
    left: 0;
    right: 0;
    bottom: 0;
    z-index: 22;
    background: #1c1c1e;
    border-radius: 24px 24px 0 0;
    padding: 20px 16px calc(16px + env(safe-area-inset-bottom, 0px));
    box-shadow: 0 -10px 40px rgba(0, 0, 0, 0.7);
    box-sizing: border-box;
  }
  form {
    display: flex;
    flex-direction: column;
    gap: 14px;
  }
  .words {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  h2 {
    margin: 0;
    font-size: 20px;
    font-weight: 700;
  }
  p {
    margin: 0;
    font-size: 15px;
    color: #a1a1a6;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .saved {
    color: #f5f5f7;
  }
  .with {
    font-size: 13px;
    color: #8e8e93;
  }
  textarea {
    box-sizing: border-box;
    width: 100%;
    padding: 12px 14px;
    border: 0;
    border-radius: 14px;
    background: #2c2c2e;
    color: #f5f5f7;
    font: inherit;
    font-size: 16px;
    line-height: 1.4;
    resize: none;
  }
  .pair {
    display: flex;
    gap: 10px;
  }
  .pair button {
    flex: 1;
    min-height: 48px;
    border: 0;
    border-radius: 14px;
    font-family: inherit;
    font-size: 16px;
    font-weight: 600;
    cursor: pointer;
  }
  .cancel {
    background: #2c2c2e;
    color: #f5f5f7;
  }
  .save {
    background: #e6fb04;
    color: #000;
  }
  .save:disabled {
    opacity: 0.4;
  }
</style>
