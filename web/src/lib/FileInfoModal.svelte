<script lang="ts">
  import { createEventDispatcher } from 'svelte';

  export let title = 'О файле';
  export let fields: { name: string; value: string }[] = [];

  const dispatch = createEventDispatcher<{ close: void }>();

  function copyAll() {
    const text = fields.map((f) => `${f.name}: ${f.value}`).join('\n');
    navigator.clipboard?.writeText(text);
  }
</script>

<div class="overlay" on:click|self={() => dispatch('close')} role="presentation">
  <div class="modal card" role="dialog" aria-modal="true">
    <div class="head">
      <h3>О файле{title ? ` — ${title}` : ''}</h3>
      <button class="x" on:click={() => dispatch('close')} aria-label="Закрыть">✕</button>
    </div>
    <div class="rows">
      <table>
        <tbody>
          {#each fields as f (f.name)}
            <tr>
              <td class="k">{f.name}</td>
              <td class="v">{f.value}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
    <div class="actions">
      <button on:click={copyAll}>Скопировать всё</button>
      <button class="primary" on:click={() => dispatch('close')}>Закрыть</button>
    </div>
  </div>
</div>

<style>
  .overlay {
    position: fixed;
    inset: 0;
    background: rgba(0, 0, 0, 0.5);
    display: flex;
    align-items: center;
    justify-content: center;
    z-index: 100;
    padding: 1rem;
  }
  .modal {
    width: 560px;
    max-width: 96vw;
    max-height: 85vh;
    padding: 1rem;
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
  }
  .head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.5rem;
  }
  .head h3 {
    margin: 0;
    font-size: 1rem;
  }
  .x {
    border: none;
    background: none;
    color: var(--text-secondary);
    cursor: pointer;
    font-size: 1rem;
  }
  .rows {
    overflow: auto;
  }
  table {
    width: 100%;
    border-collapse: collapse;
    font-size: 0.85rem;
  }
  td {
    padding: 0.3rem 0.5rem;
    border-bottom: 1px solid var(--border);
    vertical-align: top;
  }
  .k {
    color: var(--text-secondary);
    white-space: nowrap;
    width: 40%;
    font-family: monospace;
  }
  .v {
    word-break: break-word;
  }
  .actions {
    display: flex;
    gap: 0.5rem;
    justify-content: flex-end;
  }
</style>
