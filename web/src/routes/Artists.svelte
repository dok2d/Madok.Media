<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { ListResponse, Artist } from '../api/types';
  import Pager from '../lib/Pager.svelte';

  const LIMIT = 60;
  let artists: Artist[] = [];
  let page = 0;
  let total = 0;
  let error = '';
  let loading = false;
  let q = '';
  let debounce: ReturnType<typeof setTimeout>;

  async function load() {
    loading = true;
    try {
      const res = await api.get<ListResponse<Artist>>('/artists', {
        limit: LIMIT,
        offset: page * LIMIT,
        sort: 'name',
        q,
      });
      artists = res.data ?? [];
      total = res.total ?? 0;
    } catch (e) {
      error = (e as Error).message;
    } finally {
      loading = false;
    }
  }
  function onSearch() {
    clearTimeout(debounce);
    debounce = setTimeout(() => {
      page = 0;
      load();
    }, 300);
  }
  function onPage(e: CustomEvent<number>) {
    page = e.detail;
    load();
    window.scrollTo(0, 0);
  }
  onMount(load);
</script>

<div class="head">
  <h1>Исполнители</h1>
  <input type="search" placeholder="Поиск исполнителя" bind:value={q} on:input={onSearch} />
</div>
{#if error}<p class="err">{error}</p>{/if}
{#if !loading && !artists.length}
  <p class="muted">Ничего не найдено.</p>
{/if}
<ul class="grid">
  {#each artists as a}
    <li><a href={'#/music/artists/' + a.id}>{a.name}</a></li>
  {/each}
</ul>
<Pager {page} limit={LIMIT} {total} on:page={onPage} />

<style>
  .head {
    display: flex;
    justify-content: space-between;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.5rem;
  }
  .head input {
    min-width: 12rem;
  }
  .err {
    color: var(--danger);
  }
  .muted {
    color: var(--text-secondary);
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
