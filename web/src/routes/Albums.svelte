<script lang="ts">
  import { onMount } from 'svelte';
  import { querystring } from 'svelte-spa-router';
  import { api } from '../api/client';
  import { totalKeeper } from '../lib/pagedList';
  import type { ListResponse, Album, Genre } from '../api/types';
  import Pager from '../lib/Pager.svelte';
  import AlbumCard from '../lib/AlbumCard.svelte';
  import AlphabetBar from '../lib/AlphabetBar.svelte';
  import Icon from '../lib/Icon.svelte';

  const LIMIT = 60;
  let albums: Album[] = [];
  let page = 0;
  let total = 0;
  let error = '';
  let loading = true;
  let reqSeq = 0; // out-of-order response guard

  let q = '';
  let sort = 'popular'; // по умолчанию — по активности пользователя
  let order = 'asc';
  let genre = '';
  let year = '';
  let letter = '';
  let debounce: ReturnType<typeof setTimeout>;
  // Data-driven filter options only.
  let genres: Genre[] = [];
  let years: number[] = [];

  const tk = totalKeeper();
  async function load() {
    const my = ++reqSeq;
    const key = JSON.stringify([sort, order, q, letter, genre, year]);
    loading = true;
    try {
      const res = await api.get<ListResponse<Album>>('/albums', {
        limit: LIMIT,
        offset: page * LIMIT,
        sort,
        order,
        q,
        letter,
        genre_id: genre,
        year_from: year,
        year_to: year,
        ...tk.countParam(key),
      });
      if (my !== reqSeq) return;
      albums = res.data ?? [];
      total = tk.absorb(key, res.total);
    } catch (e) {
      if (my === reqSeq) error = (e as Error).message;
    } finally {
      if (my === reqSeq) loading = false;
    }
  }
  function apply() {
    page = 0;
    load();
  }
  function onSearch() {
    clearTimeout(debounce);
    debounce = setTimeout(apply, 300);
  }
  function toggleOrder() {
    order = order === 'asc' ? 'desc' : 'asc';
    apply();
  }
  function onLetter(e: CustomEvent<string>) {
    letter = e.detail;
    apply();
  }
  function resetFilters() {
    q = '';
    genre = '';
    year = '';
    letter = '';
    apply();
  }
  $: hasFilters = !!(q || genre || year || letter);
  function onPage(e: CustomEvent<number>) {
    page = e.detail;
    load();
    window.scrollTo(0, 0);
  }
  onMount(async () => {
    // Deep link from a genre page: #/music/albums?genre_id=…
    const g = new URLSearchParams($querystring).get('genre_id');
    if (g) genre = g;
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
  <h1>Альбомы {#if total}<span class="count">{total}</span>{/if}</h1>
  <div class="filters">
    <input type="search" placeholder="Поиск альбома" bind:value={q} on:input={onSearch} />
    <select bind:value={sort} on:change={apply} aria-label="Сортировка">
      <option value="popular">По активности</option>
      <option value="title">По названию</option>
      <option value="year">По году</option>
      <option value="recently_added">Недавно добавленные</option>
    </select>
    <button
      class="ord"
      on:click={toggleOrder}
      title={order === 'asc' ? 'По возрастанию' : 'По убыванию'}
      aria-label="Направление сортировки"
    >
      <Icon name={order === 'asc' ? 'arrow-up' : 'arrow-down'} size={14} />
    </button>
    {#if genres.length}
      <select bind:value={genre} on:change={apply} aria-label="Жанр">
        <option value="">Все жанры</option>
        {#each genres as g (g.id)}<option value={g.id}>{g.name}</option>{/each}
      </select>
    {/if}
    {#if years.length}
      <select bind:value={year} on:change={apply} aria-label="Год">
        <option value="">Все годы</option>
        {#each years as y (y)}<option value={String(y)}>{y}</option>{/each}
      </select>
    {/if}
    {#if hasFilters}
      <button class="reset" on:click={resetFilters}><Icon name="x" size={13} /> Сбросить</button>
    {/if}
  </div>
</div>

{#if sort === 'title'}
  <AlphabetBar value={letter} on:change={onLetter} />
{/if}

{#if error}<p class="err">{error}</p>{/if}
{#if loading && !albums.length}
  <div class="grid">
    {#each Array(12) as _, i (i)}<div class="skeleton"></div>{/each}
  </div>
{:else if !albums.length}
  <p class="muted">Ничего не найдено.</p>
{:else}
  <div class="grid">
    {#each albums as a (a.id)}
      <AlbumCard id={a.id} title={a.title} artistId={a.artist_id} artistName={a.artist_name} artists={a.artists} year={a.year} />
    {/each}
  </div>
{/if}
<Pager {page} limit={LIMIT} {total} on:page={onPage} />

<style>
  .head {
    display: flex;
    justify-content: space-between;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.5rem;
  }
  .head h1 {
    margin-bottom: var(--space-2);
  }
  .count {
    font-size: var(--fs-sm);
    font-weight: 400;
    color: var(--text-secondary);
    margin-left: 0.35rem;
  }
  .filters {
    display: flex;
    gap: 0.5rem;
    align-items: center;
    flex-wrap: wrap;
  }
  .filters input[type='search'] {
    min-width: 11rem;
  }
  .ord {
    display: inline-flex;
    align-items: center;
    padding: 0.45rem;
  }
  .reset {
    display: inline-flex;
    align-items: center;
    gap: 0.25rem;
    color: var(--text-secondary);
    background: none;
    border: none;
    font-size: var(--fs-sm);
  }
  .reset:hover {
    color: var(--danger);
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(var(--tile), 1fr));
    gap: 1rem;
    margin-top: var(--space-3);
  }
  .skeleton {
    aspect-ratio: 1 / 1;
  }
</style>
