<script lang="ts">
  // The agent's terminal, full screen: its visible screen as on the desktop,
  // pinned to the bottom where prompts and menus are, with the key bar and a
  // field to type into it. Lines aren't wrapped unless asked, so a TUI's
  // boxes and columns keep their shape; the screen pans sideways instead.
  import { screenText } from "./lib/terminal";
  import { usage } from "./lib/usage";
  import QuickKeys from "./QuickKeys.svelte";

  let {
    text,
    reader,
    canType,
    onkey,
    ontext,
    ondone,
    error,
  }: {
    text: string | null;
    /** View only: no keys and no typing. */
    reader: boolean;
    /** Typing is refused while the agent is blocked (a digit would answer unchecked). */
    canType: boolean;
    onkey: (key: string) => void;
    /** Types the text, then Enter. */
    ontext: (text: string) => Promise<boolean>;
    ondone: () => void;
    error: string | null;
  } = $props();

  const SIZES = [9, 10.5, 12, 14];
  const SIZE_KEY = "pocketewe:term-size";
  const WRAP_KEY = "pocketewe:term-wrap";
  let size = $state(readNumber(SIZE_KEY, 1));
  let wrap = $state(readNumber(WRAP_KEY, 0) === 1);

  function readNumber(key: string, fallback: number): number {
    try {
      const n = Number(localStorage.getItem(key));
      return localStorage.getItem(key) !== null && Number.isFinite(n) ? n : fallback;
    } catch {
      return fallback;
    }
  }
  function keep(key: string, value: number) {
    try {
      localStorage.setItem(key, String(value));
    } catch {
      // Storage blocked: the setting lasts for this visit only.
    }
  }
  function step(by: number) {
    size = Math.min(Math.max(size + by, 0), SIZES.length - 1);
    keep(SIZE_KEY, size);
  }
  function toggleWrap() {
    wrap = !wrap;
    keep(WRAP_KEY, wrap ? 1 : 0);
  }

  const shown = $derived(text === null ? null : screenText(text));

  // Follow the bottom, where the agent's prompt or menu is, unless scrolled up.
  let screen = $state<HTMLElement | null>(null);
  let follow = $state(true);
  function onscroll() {
    if (!screen) return;
    follow = screen.scrollTop + screen.clientHeight >= screen.scrollHeight - 24;
  }
  function toBottom() {
    if (!screen) return;
    screen.scrollTop = screen.scrollHeight;
    follow = true;
  }
  $effect(() => {
    // Re-pin after every new screen, size or wrap change.
    void shown;
    void size;
    void wrap;
    if (follow && screen) screen.scrollTop = screen.scrollHeight;
  });

  let typed = $state("");
  let sending = $state(false);
  async function send(e: SubmitEvent) {
    e.preventDefault();
    if (!typed || sending) return;
    sending = true;
    if (await ontext(typed)) typed = "";
    sending = false;
  }
</script>

<section class="term" aria-label="Terminal" {@attach usage.layer("terminal")}>
  <div class="bar">
    <span class="title">Terminal</span>
    <span class="tools">
      <button type="button" class="tool" aria-label="Smaller text" disabled={size === 0} onclick={() => step(-1)}>A−</button>
      <button type="button" class="tool" aria-label="Larger text" disabled={size === SIZES.length - 1} onclick={() => step(1)}>A+</button>
      <button type="button" class={["tool", wrap && "on"]} aria-pressed={wrap} onclick={toggleWrap}>Wrap</button>
      <button type="button" class="done" onclick={ondone} {@attach (node) => node.focus()}>Done</button>
    </span>
  </div>
  <div class="screen-wrap">
    <pre
      bind:this={screen}
      {onscroll}
      class={[wrap && "wrap"]}
      style:font-size={`${SIZES[size]}px`}>{shown ?? "Waiting for the screen…"}</pre>
    {#if !follow}
      <button type="button" class="bottom" onclick={toBottom}>↓ Latest</button>
    {/if}
  </div>
  {#if error}
    <p class="error" role="alert">{error}</p>
  {/if}
  {#if !reader}
    {#if canType}
      <form class="type" onsubmit={send}>
        <label for="term-type" class="sr">Type into the terminal</label>
        <input
          id="term-type"
          type="text"
          placeholder="Type, then Enter"
          autocomplete="off"
          autocapitalize="off"
          spellcheck="false"
          enterkeyhint="send"
          bind:value={typed}
        />
        <button type="submit" disabled={!typed || sending} onpointerdown={(e) => e.preventDefault()}>Send</button>
      </form>
    {:else}
      <p class="hint">It's asking: keys only, so nothing typed can answer by accident.</p>
    {/if}
    <QuickKeys {onkey} />
  {/if}
</section>

<style>
  .term {
    position: absolute;
    inset: 0;
    z-index: 5;
    background: #000;
    display: flex;
    flex-direction: column;
    padding: 6px 10px calc(10px + env(safe-area-inset-bottom, 0px));
    box-sizing: border-box;
    gap: 8px;
  }
  .bar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding-left: 4px;
  }
  .title {
    font-size: 17px;
    font-weight: 600;
  }
  .tools {
    display: flex;
    align-items: center;
    gap: 4px;
  }
  .tool {
    min-height: 36px;
    min-width: 40px;
    padding: 0 8px;
    border: 0;
    border-radius: 8px;
    background: #2c2c2e;
    color: #f5f5f7;
    font-family: Inter, sans-serif;
    font-size: 14px;
    font-weight: 600;
    cursor: pointer;
  }
  .tool.on {
    background: #f5f5f7;
    color: #000;
  }
  .tool:disabled {
    opacity: 0.4;
  }
  .done {
    min-height: 44px;
    padding: 0 8px;
    border: 0;
    background: transparent;
    color: #e6fb04;
    font-family: Inter, sans-serif;
    font-size: 16px;
    font-weight: 600;
    cursor: pointer;
  }
  .screen-wrap {
    flex: 1;
    min-height: 0;
    position: relative;
    display: flex;
  }
  pre {
    flex: 1;
    min-width: 0;
    margin: 0;
    overflow: auto;
    overscroll-behavior: contain;
    background: #0d0d0d;
    border: 0.5px solid #2c2c2e;
    border-radius: 12px;
    padding: 10px;
    font-family: "JetBrains Mono", monospace;
    line-height: 1.4;
    color: #d1d1d6;
    white-space: pre;
    tab-size: 8;
  }
  pre.wrap {
    white-space: pre-wrap;
    word-break: break-word;
  }
  .bottom {
    position: absolute;
    right: 10px;
    bottom: 10px;
    min-height: 36px;
    padding: 0 12px;
    border: 0;
    border-radius: 18px;
    background: #e6fb04;
    color: #000;
    font-family: Inter, sans-serif;
    font-size: 14px;
    font-weight: 600;
    box-shadow: 0 4px 16px rgba(0, 0, 0, 0.6);
    cursor: pointer;
  }
  .type {
    display: flex;
    gap: 6px;
  }
  .type input {
    flex: 1;
    min-width: 0;
    min-height: 42px;
    border-radius: 10px;
    border: 0;
    background: #1c1c1e;
    color: #f5f5f7;
    padding: 0 12px;
    font-family: "JetBrains Mono", monospace;
    font-size: 16px;
  }
  .type button {
    min-height: 42px;
    padding: 0 14px;
    border: 0;
    border-radius: 10px;
    background: #e6fb04;
    color: #000;
    font-family: Inter, sans-serif;
    font-size: 15px;
    font-weight: 600;
  }
  .type button:disabled {
    opacity: 0.4;
  }
  .hint,
  .error {
    margin: 0;
    font-size: 14px;
    color: #8e8e93;
  }
  .error {
    color: #ffb340;
  }
  .sr {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip: rect(0 0 0 0);
  }
</style>
