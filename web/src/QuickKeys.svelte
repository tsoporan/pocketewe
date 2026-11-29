<script lang="ts">
  // The key bar: every key goes straight to the agent's terminal.
  import { KEY_ROWS } from "./lib/words";

  let { onkey, disabled = false }: { onkey: (key: string) => void; disabled?: boolean } = $props();
</script>

<div class="keys" role="group" aria-label="Keys">
  {#each KEY_ROWS as row, r (r)}
    <div class="row" style:--n={row.length}>
      {#each row as k (k.key)}
        <button type="button" aria-label={k.name} {disabled} onpointerdown={(e) => e.preventDefault()} onclick={() => onkey(k.key)}>{k.label}</button>
      {/each}
    </div>
  {/each}
</div>

<style>
  .keys {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .row {
    display: grid;
    grid-template-columns: repeat(var(--n), minmax(0, 1fr));
    gap: 6px;
  }
  button {
    min-height: 42px;
    border-radius: 10px;
    border: 0;
    background: #3a3a3c;
    color: #f5f5f7;
    font-family: Inter, sans-serif;
    font-size: 15px;
    font-weight: 600;
    cursor: pointer;
    padding: 0;
    touch-action: manipulation;
  }
  button:active {
    background: #48484a;
  }
  button:disabled {
    opacity: 0.4;
  }
</style>
