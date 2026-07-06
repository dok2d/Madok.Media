<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import { totalKeeper } from '../lib/pagedList';
  import type { ListResponse, Movie } from '../api/types';
  import Pager from '../lib/Pager.svelte';
  import VideoCard from '../lib/VideoCard.svelte';
  import Icon from '../lib/Icon.svelte';

  const LIMIT = 60;
  let movies: Movie[] = [];
  let page = 0;
  let total = 0;
  let error = '';
  let loading = true;
  let q = '';
  let sort: 'title' | 'year' | 'recently_added' = 'title';
  const tk = totalKeeper();

  let reqSeq = 0;
  async function load() {
    const my = ++reqSeq;
    loading = true;
    try {
      const res = await api.get<ListResponse<Movie>>('/movies', {
        limit: LIMIT,
        offset: page * LIMIT,
        q,
        sort,
        order: sort === 'recently_added' ? 'desc' : 'asc',
        ...tk.countParam('movies:' + q + ':' + sort),
      });
      if (my !== reqSeq) return;
      movies = res.data ?? [];
      total = tk.absorb('movies:' + q + ':' + sort, res.total);
    } catch (e) {
      if (my === reqSeq) error = (e as Error).message;
    } finally {
      if (my === reqSeq) loading = false;
    }
  }
  let debounce: ReturnType<typeof setTimeout>;
  function onSearch() {
    clearTimeout(debounce);
    debounce = setTimeout(() => {
      page = 0;
      load();
    }, 300);
  }
  function onSort() {
    page = 0;
    load();
  }
  function onPage(e: CustomEvent<number>) {
    page = e.detail;
    load();
    window.scrollTo(0, 0);
  }
  onMount(load);
</script>

<div class="head">
  <h1>Фильмы {#if total > 0}<span class="count">{total}</span>{/if}</h1>
  <div class="tools">
    <input type="search" placeholder="Поиск по названию" bind:value={q} on:input={onSearch} />
    <select bind:value={sort} on:change={onSort} aria-label="Сортировка">
      <option value="title">По названию</option>
      <option value="year">По году</option>
      <option value="recently_added">Сначала новые</option>
    </select>
  </div>
</div>
{#if error}<p class="err">{error}</p>{/if}

{#if loading && !movies.length}
  <div class="grid">
    {#each Array(12) as _, i (i)}<div class="skel"><div class="skeleton thumb"></div><div class="skeleton line"></div></div>{/each}
  </div>
{:else if !movies.length}
  <p class="muted empty">
    {#if q}<Icon name="search" size={18} /> По запросу «{q}» ничего не найдено.{:else}Фильмов пока нет.{/if}
  </p>
{:else}
  <div class="grid" class:dim={loading}>
    {#each movies as m (m.id)}
      <VideoCard id={m.id} title={m.title} year={m.year} />
    {/each}
  </div>
  <Pager {page} limit={LIMIT} {total} on:page={onPage} />
{/if}

<style>
  .head {
    display: flex;
    justify-content: space-between;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--space-2);
    margin-bottom: var(--space-3);
  }
  .head h1 {
    margin: 0;
  }
  .count {
    font-size: var(--fs-sm);
    font-weight: 400;
    color: var(--text-secondary);
    margin-left: 0.35rem;
  }
  .tools {
    display: flex;
    gap: var(--space-2);
    align-items: center;
    flex-wrap: wrap;
  }
  .tools input[type='search'] {
    min-width: 14rem;
  }
  .err {
    color: var(--danger);
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(var(--tile-wide), 1fr));
    gap: var(--space-4);
    transition: opacity 0.15s ease;
  }
  .grid.dim {
    opacity: 0.55;
    pointer-events: none;
  }
  .skel .thumb {
    aspect-ratio: 16 / 9;
    border-radius: 6px;
  }
  .skel .line {
    height: 14px;
    margin-top: 0.4rem;
    width: 70%;
    border-radius: var(--radius-xs);
  }
  .empty {
    text-align: center;
    padding: var(--space-6) 0;
    display: flex;
    align-items: center;
    justify-content: center;
    gap: var(--space-2);
  }
</style>
