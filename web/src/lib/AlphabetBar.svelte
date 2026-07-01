<script lang="ts">
  // Horizontal alphabet strip for jumping straight to a letter in long
  // catalogues. '#' groups names starting with digits/symbols; empty = all.
  import { createEventDispatcher } from 'svelte';

  export let value = ''; // active letter ('' = all)

  const RU = 'АБВГДЕЖЗИКЛМНОПРСТУФХЦЧШЩЭЮЯ'.split('');
  const EN = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ'.split('');

  const dispatch = createEventDispatcher<{ change: string }>();
  function pick(l: string) {
    dispatch('change', value === l ? '' : l);
  }
</script>

<div class="abc" role="tablist" aria-label="Алфавитный фильтр">
  <button class:on={value === ''} on:click={() => dispatch('change', '')}>Все</button>
  {#each RU as l (l)}
    <button class:on={value === l} on:click={() => pick(l)}>{l}</button>
  {/each}
  <span class="gap"></span>
  {#each EN as l (l)}
    <button class:on={value === l} on:click={() => pick(l)}>{l}</button>
  {/each}
  <button class:on={value === '#'} on:click={() => pick('#')}>#</button>
</div>

<style>
  .abc {
    display: flex;
    gap: 2px;
    overflow-x: auto;
    padding: 0.25rem 0 0.5rem;
    scrollbar-width: thin;
  }
  .abc button {
    border: none;
    background: none;
    padding: 0.25rem 0.4rem;
    min-width: 1.7rem;
    font-size: var(--fs-xs);
    color: var(--text-secondary);
    border-radius: var(--radius-xs);
    flex: 0 0 auto;
  }
  .abc button:hover {
    color: var(--text-primary);
    background: var(--bg-secondary);
  }
  .abc button.on {
    background: var(--accent);
    color: var(--accent-text);
  }
  .gap {
    width: 0.5rem;
    flex: 0 0 auto;
  }
</style>
