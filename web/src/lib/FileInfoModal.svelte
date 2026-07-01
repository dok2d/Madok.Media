<script lang="ts">
  import { createEventDispatcher } from 'svelte';
  import Modal from './Modal.svelte';
  import { copyText } from './clipboard';

  export let title = 'О файле';
  export let fields: { name: string; value: string }[] = [];

  const dispatch = createEventDispatcher<{ close: void }>();

  let copied: boolean | null = null; // null = untouched, false = failed
  async function copyAll() {
    const text = fields.map((f) => `${f.name}: ${f.value}`).join('\n');
    copied = await copyText(text);
    setTimeout(() => (copied = null), 2000);
  }
</script>

<Modal title={`О файле${title ? ` — ${title}` : ''}`} width="560px" on:close={() => dispatch('close')}>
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
  <svelte:fragment slot="actions">
    <button on:click={copyAll}>
      {copied === true ? 'Скопировано ✓' : copied === false ? 'Не удалось' : 'Скопировать всё'}
    </button>
    <button class="primary" on:click={() => dispatch('close')}>Закрыть</button>
  </svelte:fragment>
</Modal>

<style>
  .rows {
    overflow: auto;
  }
  table {
    width: 100%;
    border-collapse: collapse;
    font-size: var(--fs-sm);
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
</style>
