<script lang="ts">
  import { onMount } from 'svelte';
  import { querystring, push } from 'svelte-spa-router';
  import { api } from '../api/client';
  import type { ListResponse, Track, Genre } from '../api/types';
  import { engine } from '../audio/engine';
  import TrackList from '../lib/TrackList.svelte';
  import Pager from '../lib/Pager.svelte';
  import Icon from '../lib/Icon.svelte';
  import { parseQuery, buildHash } from '../lib/url';

  const LIMIT = 100;
  let tracks: Track[] = [];
  let error = '';
  let loading = false;
  let sort = 'title';
  let order = 'asc';
  let bpmFrom = '';
  let bpmTo = '';
  let genre = '';
  let page = 0;
  let total = 0;

  // Only offer filters that actually match data (no dead filters).
  let genres: Genre[] = [];
  let hasBpm = false;
  onMount(async () => {
    try {
      const f = await api.get<{ genres: Genre[]; has_bpm: boolean }>('/catalog/facets');
      genres = f.genres ?? [];
      hasBpm = !!f.has_bpm;
    } catch {
      /* facets are optional */
    }
  });

  // Re-load whenever the query string changes (shareable URLs).
  $: load($querystring ?? '');

  async function load(qs: string) {
    const q = parseQuery(qs);
    sort = q.sort ?? 'title';
    order = q.order ?? 'asc';
    bpmFrom = q.bpm_from ?? '';
    bpmTo = q.bpm_to ?? '';
    genre = q.genre_id ?? '';
    page = Number(q.page ?? '0') || 0;
    loading = true;
    error = '';
    try {
      const res = await api.get<ListResponse<Track>>('/tracks', {
        limit: LIMIT,
        offset: page * LIMIT,
        sort,
        order,
        bpm_from: bpmFrom,
        bpm_to: bpmTo,
        genre_id: genre,
      });
      tracks = res.data ?? [];
      total = res.total ?? 0;
    } catch (e) {
      error = (e as Error).message;
    } finally {
      loading = false;
    }
  }

  $: filterParams = { sort, order, bpm_from: bpmFrom, bpm_to: bpmTo, genre_id: genre };
  // Filter change resets to the first page; pagination keeps the filters.
  function apply() {
    push(buildHash('/music/tracks', filterParams).slice(1));
  }
  function onPage(e: CustomEvent<number>) {
    push(buildHash('/music/tracks', { ...filterParams, page: String(e.detail) }).slice(1));
    window.scrollTo(0, 0);
  }
</script>

<div class="head">
  <h1>Треки</h1>
  <div class="filters">
    <select bind:value={sort} on:change={apply}>
      <option value="title">По названию</option>
      <option value="recently_added">Недавно добавленные</option>
      {#if hasBpm}<option value="bpm">По BPM</option>{/if}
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
    {#if hasBpm}
      <input type="number" placeholder="BPM от" bind:value={bpmFrom} on:change={apply} />
      <input type="number" placeholder="BPM до" bind:value={bpmTo} on:change={apply} />
    {/if}
    <button class="primary" on:click={() => engine.playQueue(tracks, 0)} disabled={!tracks.length}
      ><Icon name="play" size={14} /> Всё</button
    >
  </div>
</div>

{#if error}<p class="err">{error}</p>{/if}
{#if loading}<p class="muted">Загрузка…</p>{:else if !tracks.length}<p class="muted">
    Ничего не найдено.
  </p>{:else}<TrackList {tracks} on:changed={() => load($querystring ?? '')} />
  <Pager {page} limit={LIMIT} {total} on:page={onPage} />{/if}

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
  }
  .filters input {
    width: 6rem;
  }
  .err {
    color: var(--danger);
  }
  .muted {
    color: var(--text-secondary);
  }
</style>
