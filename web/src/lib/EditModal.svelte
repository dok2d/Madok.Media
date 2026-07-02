<script lang="ts">
  import { createEventDispatcher } from 'svelte';
  import Modal from './Modal.svelte';

  export let title = 'Редактирование';
  // fields: editable rows. 'number' → numeric input; 'year' → numeric without
  // spinner arrows; 'textarea' → multiline.
  export let fields: {
    key: string;
    label: string;
    value: string | number;
    type?: 'text' | 'number' | 'year' | 'textarea';
  }[] = [];

  const dispatch = createEventDispatcher<{ save: Record<string, string | number>; close: void }>();
  let values: Record<string, string | number> = Object.fromEntries(fields.map((f) => [f.key, f.value]));

  function save() {
    dispatch('save', values);
  }
</script>

<Modal {title} on:close={() => dispatch('close')}>
  {#each fields as f}
    <label>
      {f.label}
      {#if f.type === 'year'}
        <input type="number" class="nospin" inputmode="numeric" bind:value={values[f.key]} />
      {:else if f.type === 'number'}
        <input type="number" bind:value={values[f.key]} />
      {:else if f.type === 'textarea'}
        <textarea rows="4" bind:value={values[f.key]}></textarea>
      {:else}
        <input type="text" bind:value={values[f.key]} />
      {/if}
    </label>
  {/each}
  <svelte:fragment slot="actions">
    <button on:click={() => dispatch('close')}>Отмена</button>
    <button class="primary" on:click={save}>Сохранить</button>
  </svelte:fragment>
</Modal>

<style>
  label {
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
    font-size: var(--fs-sm);
    color: var(--text-secondary);
  }
  textarea {
    font: inherit;
    padding: 0.4rem 0.6rem;
    border: 1px solid var(--border);
    border-radius: var(--radius-sm);
    background: var(--bg-elevated);
    color: var(--text-primary);
    resize: vertical;
  }
</style>
