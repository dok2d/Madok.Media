<script lang="ts">
  import { createEventDispatcher } from 'svelte';
  import Icon from './Icon.svelte';

  export let page = 0; // 0-based
  export let limit = 60;
  export let total = 0;

  const dispatch = createEventDispatcher<{ page: number }>();
  $: pages = Math.max(1, Math.ceil(total / limit));
  $: go = (p: number) => {
    if (p >= 0 && p < pages && p !== page) dispatch('page', p);
  };
</script>

{#if total > limit}
  <div class="pager">
    <button on:click={() => go(page - 1)} disabled={page <= 0}><Icon name="chevron-left" size={14} /> Назад</button>
    <span class="muted">стр. {page + 1} из {pages} · всего {total}</span>
    <button on:click={() => go(page + 1)} disabled={page >= pages - 1}>Вперёд <Icon name="chevron-right" size={14} /></button>
  </div>
{/if}

<style>
  .pager {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    margin: 1rem 0;
  }
  .muted {
    color: var(--text-secondary);
    font-size: 0.9rem;
  }
  button {
    padding: 0.35rem 0.7rem;
  }
</style>
