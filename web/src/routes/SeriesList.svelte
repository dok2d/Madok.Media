<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import { totalKeeper } from '../lib/pagedList';
  import type { ListResponse, Series } from '../api/types';
  import Pager from '../lib/Pager.svelte';

  const LIMIT = 60;
  let series: Series[] = [];
  let page = 0;
  let total = 0;
  let error = '';
  const tk = totalKeeper();
  async function load() {
    try {
      const res = await api.get<ListResponse<Series>>('/series', {
        limit: LIMIT,
        offset: page * LIMIT,
        ...tk.countParam('series'),
      });
      series = res.data ?? [];
      total = tk.absorb('series', res.total);
    } catch (e) {
      error = (e as Error).message;
    }
  }
  function onPage(e: CustomEvent<number>) {
    page = e.detail;
    load();
    window.scrollTo(0, 0);
  }
  onMount(load);
</script>

<h1>Сериалы</h1>
{#if error}<p class="err">{error}</p>{/if}
<ul class="grid">
  {#each series as s}
    <li><a href={'#/video/series/' + s.id}>{s.title}</a></li>
  {/each}
</ul>
<Pager {page} limit={LIMIT} {total} on:page={onPage} />

<style>
  .err {
    color: var(--danger);
  }
  .grid {
    list-style: none;
    padding: 0;
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(180px, 1fr));
    gap: 0.5rem;
  }
  .grid li {
    padding: 0.6rem;
    background: var(--bg-secondary);
    border-radius: 6px;
  }
</style>
