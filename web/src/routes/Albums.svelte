<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { ListResponse, Album, Genre } from '../api/types';
  import Pager from '../lib/Pager.svelte';
  import AlbumCard from '../lib/AlbumCard.svelte';

  const LIMIT = 60;
  let albums: Album[] = [];
  let page = 0;
  let total = 0;
  let error = '';
  let loading = false;

  let sort = 'title';
  let order = 'asc';
  let genre = '';
  let year = '';
  // Data-driven filter options only.
  let genres: Genre[] = [];
  let years: number[] = [];

  async function load() {
    loading = true;
    try {
      const res = await api.get<ListResponse<Album>>('/albums', {
        limit: LIMIT,
        offset: page * LIMIT,
        sort,
        order,
        genre_id: genre,
        year_from: year,
        year_to: year,
      });
      albums = res.data ?? [];
      total = res.total ?? 0;
    } catch (e) {
      error = (e as Error).message;
    } finally {
      loading = false;
    }
  }
  function apply() {
    page = 0;
    load();
  }
  function onPage(e: CustomEvent<number>) {
    page = e.detail;
    load();
    window.scrollTo(0, 0);
  }
  onMount(async () => {
    try {
      const f = await api.get<{ genres: Genre[]; years: number[] }>('/catalog/facets');
      genres = f.genres ?? [];
      years = f.years ?? [];
    } catch {
      /* optional */
    }
    await load();
  });
</script>

<div class="head">
  <h1>Альбомы</h1>
  <div class="filters">
    <select bind:value={sort} on:change={apply}>
      <option value="title">По названию</option>
      <option value="year">По году</option>
      <option value="recently_added">Недавно добавленные</option>
    </select>
    <select bind:value={order} on:change={apply}>
      <option value="asc">↑</option>
      <option value="desc">↓</option>
    </select>
    {#if genres.length}
      <select bind:value={genre} on:change={apply}>
        <option value="">Все жанры</option>
        {#each genres as g (g.id)}<option value={g.id}>{g.name}</option>{/each}
      </select>
    {/if}
    {#if years.length}
      <select bind:value={year} on:change={apply}>
        <option value="">Все годы</option>
        {#each years as y (y)}<option value={String(y)}>{y}</option>{/each}
      </select>
    {/if}
  </div>
</div>
{#if error}<p class="err">{error}</p>{/if}
{#if !loading && !albums.length}
  <p class="muted">Ничего не найдено.</p>
{/if}
<div class="grid">
  {#each albums as a (a.id)}
    <AlbumCard id={a.id} title={a.title} artistId={a.artist_id} artistName={a.artist_name} artists={a.artists} year={a.year} />
  {/each}
</div>
<Pager {page} limit={LIMIT} {total} on:page={onPage} />

<style>
  .head {
    display: flex;
    justify-content: space-between;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.5rem;
  }
  .filters {
    display: flex;
    gap: 0.5rem;
    align-items: center;
    flex-wrap: wrap;
  }
  .err {
    color: var(--danger);
  }
  .muted {
    color: var(--text-secondary);
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(160px, 1fr));
    gap: 1rem;
  }
</style>
