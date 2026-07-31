<script lang="ts">
  import { onMount } from 'svelte';
  import { querystring, push } from 'svelte-spa-router';
  import { api } from '../api/client';
  import { totalKeeper } from '../lib/pagedList';
  import type { ListResponse, Track, Genre } from '../api/types';
  import { engine } from '../audio/engine';
  import TrackList from '../lib/TrackList.svelte';
  import Pager from '../lib/Pager.svelte';
  import Icon from '../lib/Icon.svelte';
  import AlphabetBar from '../lib/AlphabetBar.svelte';
  import { parseQuery, buildHash } from '../lib/url';

  const LIMIT = 100;
  let tracks: Track[] = [];
  let error = '';
  let loading = true;
  let q = '';
  let sort = 'popular'; // по умолчанию — по активности пользователя
  let order = 'asc';
  let bpmFrom = '';
  let bpmTo = '';
  let genre = '';
  let letter = '';
  let page = 0;
  let total = 0;
  let reqSeq = 0; // out-of-order response guard
  const tk = totalKeeper();
  let debounce: ReturnType<typeof setTimeout>;

  // Only offer filters that actually match data (no dead filters).
  let genres: Genre[] = [];
  let hasBpm = false;
  let hasDance = false;
  onMount(async () => {
    try {
      const f = await api.get<{ genres: Genre[]; has_bpm: boolean; has_danceability?: boolean }>('/catalog/facets');
      genres = f.genres ?? [];
      hasBpm = !!f.has_bpm;
      hasDance = !!f.has_danceability;
    } catch {
      /* facets are optional */
    }
  });

  // Re-load whenever the query string changes (shareable URLs).
  $: load($querystring ?? '');

  async function load(qs: string) {
    const my = ++reqSeq;
    const p = parseQuery(qs);
    q = p.q ?? '';
    sort = p.sort ?? 'popular';
    order = p.order ?? 'asc';
    bpmFrom = p.bpm_from ?? '';
    bpmTo = p.bpm_to ?? '';
    genre = p.genre_id ?? '';
    letter = p.letter ?? '';
    page = Number(p.page ?? '0') || 0;
    // count(*) is the expensive part on big libraries — skip it while paging
    // within the same filters and keep the total we already know.
    const filterKey = JSON.stringify([q, sort, order, bpmFrom, bpmTo, genre, letter]);
    loading = true;
    error = '';
    try {
      const res = await api.get<ListResponse<Track>>('/tracks', {
        limit: LIMIT,
        offset: page * LIMIT,
        sort,
        order,
        q,
        bpm_from: bpmFrom,
        bpm_to: bpmTo,
        genre_id: genre,
        letter,
        ...tk.countParam(filterKey),
      });
      if (my !== reqSeq) return;
      tracks = res.data ?? [];
      total = tk.absorb(filterKey, res.total);
    } catch (e) {
      if (my === reqSeq) error = (e as Error).message;
    } finally {
      if (my === reqSeq) loading = false;
    }
  }

  // NOTE: not a `$:` reactive value — reactive statements recompute AFTER the
  // event handler finishes, so apply() called from on:change would push the
  // PREVIOUS filter set into the URL and the list lagged one click behind the
  // select (the "genre switch glitch"). A plain function reads live values.
  function currentFilters(): Record<string, string> {
    return { q, sort, order, bpm_from: bpmFrom, bpm_to: bpmTo, genre_id: genre, letter };
  }
  // Filter change resets to the first page; pagination keeps the filters.
  function apply() {
    push(buildHash('/music/tracks', currentFilters()).slice(1));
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
    bpmFrom = '';
    bpmTo = '';
    genre = '';
    letter = '';
    apply();
  }
  $: hasFilters = !!(q || bpmFrom || bpmTo || genre || letter);
  function onPage(e: CustomEvent<number>) {
    push(buildHash('/music/tracks', { ...currentFilters(), page: String(e.detail) }).slice(1));
    window.scrollTo(0, 0);
  }
</script>

<div class="head">
  <h1>Треки {#if total}<span class="count">{total}</span>{/if}</h1>
  <div class="filters">
    <input type="search" placeholder="Поиск трека" bind:value={q} on:input={onSearch} />
    <select bind:value={sort} on:change={apply} aria-label="Сортировка">
      <option value="popular">По активности</option>
      <option value="title">По названию</option>
      <option value="recently_added">Недавно добавленные</option>
      {#if hasBpm}<option value="bpm">По BPM</option>{/if}
      {#if hasDance}<option value="danceability">По танцевальности</option>{/if}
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
    {#if hasBpm}
      <input class="bpm" type="number" placeholder="BPM от" bind:value={bpmFrom} on:change={apply} />
      <input class="bpm" type="number" placeholder="до" bind:value={bpmTo} on:change={apply} />
    {/if}
    {#if hasFilters}
      <button class="reset" on:click={resetFilters}><Icon name="x" size={13} /> Сбросить</button>
    {/if}
    <button class="primary" on:click={() => engine.playQueue(tracks, 0)} disabled={!tracks.length}
      ><Icon name="play" size={14} /> Слушать страницу</button
    >
  </div>
</div>

{#if sort === 'title'}
  <AlphabetBar value={letter} on:change={onLetter} />
{/if}

{#if error}<p class="err">{error}</p>{/if}
{#if loading && !tracks.length}
  <div class="skeletons">
    {#each Array(10) as _, i (i)}<div class="skeleton skelrow"></div>{/each}
  </div>
{:else if !tracks.length}
  <p class="muted">Ничего не найдено.</p>
{:else}
  <div class="list" class:dim={loading}>
    <TrackList {tracks} on:changed={() => load($querystring ?? '')} />
  </div>
  <Pager {page} limit={LIMIT} {total} on:page={onPage} />
{/if}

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
  .filters .bpm {
    width: 5.5rem;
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
  /* Keep the previous page visible (dimmed) while the next one loads — no
     full-list flicker on every pagination click. */
  .list.dim {
    opacity: 0.55;
    pointer-events: none;
    transition: opacity 0.15s ease;
  }
  .skeletons {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    margin-top: var(--space-3);
  }
  .skelrow {
    height: 52px;
    border-radius: var(--radius-sm);
  }
</style>
