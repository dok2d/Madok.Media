<script lang="ts">
  import { createEventDispatcher } from 'svelte';

  export let title = 'Редактирование';
  // fields: editable rows. type 'number' renders a numeric input.
  export let fields: {
    key: string;
    label: string;
    value: string | number;
    type?: 'text' | 'number' | 'textarea';
  }[] = [];

  const dispatch = createEventDispatcher<{ save: Record<string, string | number>; close: void }>();
  let values: Record<string, string | number> = Object.fromEntries(fields.map((f) => [f.key, f.value]));

  function save() {
    dispatch('save', values);
  }
</script>

<div class="overlay" on:click|self={() => dispatch('close')} role="presentation">
  <div class="modal card" role="dialog" aria-modal="true">
    <h3>{title}</h3>
    {#each fields as f}
      <label>
        {f.label}
        {#if f.type === 'number'}
          <input type="number" bind:value={values[f.key]} />
        {:else if f.type === 'textarea'}
          <textarea rows="4" bind:value={values[f.key]}></textarea>
        {:else}
          <input type="text" bind:value={values[f.key]} />
        {/if}
      </label>
    {/each}
    <div class="actions">
      <button class="primary" on:click={save}>Сохранить</button>
      <button on:click={() => dispatch('close')}>Отмена</button>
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
  }
  .modal {
    min-width: 320px;
    max-width: 90vw;
    padding: 1rem;
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
  }
  label {
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
    font-size: 0.85rem;
    color: var(--text-secondary);
  }
  input,
  textarea {
    padding: 0.4rem;
    font: inherit;
    border: 1px solid var(--border);
    border-radius: 6px;
    background: var(--bg-elevated);
    color: var(--text-primary);
    resize: vertical;
  }
  .actions {
    display: flex;
    gap: 0.5rem;
    justify-content: flex-end;
    margin-top: 0.5rem;
  }
</style>
