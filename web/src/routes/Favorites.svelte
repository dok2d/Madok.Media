<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { Album, Artist, ListResponse, Track } from '../api/types';
  import { engine } from '../audio/engine';
  import TrackList from '../lib/TrackList.svelte';
  import AlbumCard from '../lib/AlbumCard.svelte';
  import Pager from '../lib/Pager.svelte';
  import Icon from '../lib/Icon.svelte';
  import { coverFallback } from '../lib/coverFallback';

  const LIMIT = 100;
  let tracks: Track[] = [];
  let page = 0;
  let total = 0;
  let error = '';
  let loading = true;

  async function load() {
    loading = true;
    try {
      const res = await api.get<ListResponse<Track>>('/favorites/tracks', {
        limit: LIMIT,
        offset: page * LIMIT,
      });
      tracks = res.data ?? [];
      total = res.total ?? 0;
    } catch (e) {
      error = (e as Error).message;
    } finally {
      loading = false;
    }
  }
  function onPage(e: CustomEvent<number>) {
    page = e.detail;
    load();
    window.scrollTo(0, 0);
  }

  // Liked albums / artists live in their own tabs, loaded lazily on first open.
  type Tab = 'tracks' | 'albums' | 'artists';
  let tab: Tab = 'tracks';
  let albums: Album[] | null = null;
  let artists: Artist[] | null = null;
  async function openTab(t: Tab) {
    tab = t;
    try {
      if (t === 'albums' && albums === null)
        albums = (await api.get<{ data: Album[] }>('/favorites/albums')).data ?? [];
      if (t === 'artists' && artists === null)
        artists = (await api.get<{ data: Artist[] }>('/favorites/artists')).data ?? [];
    } catch (e) {
      error = (e as Error).message;
    }
  }
  function initial(name: string): string {
    return (name || '?').trim().charAt(0).toUpperCase();
  }
  onMount(load);
</script>

<h1>Избранное</h1>
{#if error}<p class="err">{error}</p>{/if}
<nav class="tabs">
  <button class:active={tab === 'tracks'} on:click={() => openTab('tracks')}>Треки</button>
  <button class:active={tab === 'albums'} on:click={() => openTab('albums')}>Альбомы</button>
  <button class:active={tab === 'artists'} on:click={() => openTab('artists')}>Исполнители</button>
</nav>

{#if tab === 'tracks'}
  <div class="bar">
    <button class="primary" on:click={() => engine.playQueue(tracks, 0)} disabled={!tracks.length}
      ><Icon name="play" size={14} /> Воспроизвести всё</button
    >
    <button on:click={() => engine.appendToQueue(tracks)} disabled={!tracks.length}>В очередь</button>
  </div>
  {#if loading}
    <p class="muted">Загрузка…</p>
  {:else}
    <TrackList {tracks} context={{ type: 'favorites' }} on:changed={load} />
    <Pager {page} limit={LIMIT} {total} on:page={onPage} />
  {/if}
{:else if tab === 'albums'}
  {#if albums === null}
    <p class="muted">Загрузка…</p>
  {:else if !albums.length}
    <p class="muted empty">Пока ни одного любимого альбома — ♥ на странице альбома.</p>
  {:else}
    <div class="grid">
      {#each albums as a (a.id)}
        <AlbumCard id={a.id} title={a.title} artistId={a.artist_id} artistName={a.artist_name} artists={a.artists} year={a.year} />
      {/each}
    </div>
  {/if}
{:else if artists === null}
  <p class="muted">Загрузка…</p>
{:else if !artists.length}
  <p class="muted empty">Пока ни одного любимого исполнителя — ♥ на странице исполнителя.</p>
{:else}
  <div class="agrid">
    {#each artists as a (a.id)}
      <a class="artist" href={'#/music/artists/' + a.id}>
        <span class="face">
          {#if a.has_image}
            <img src={`/api/v1/covers/${a.id}?size=256`} alt="" loading="lazy" use:coverFallback={'artist'} />
          {:else if a.cover_album_id}
            <img src={`/api/v1/covers/${a.cover_album_id}?size=256`} alt="" loading="lazy" use:coverFallback={'artist'} />
          {:else}
            <span class="letter">{initial(a.name)}</span>
          {/if}
        </span>
        <span class="nm">{a.name}</span>
      </a>
    {/each}
  </div>
{/if}

<style>
  .err {
    color: var(--danger);
  }
  .muted {
    color: var(--text-secondary);
  }
  .bar {
    display: flex;
    gap: 0.5rem;
    margin-bottom: 1rem;
  }
  .tabs {
    display: flex;
    gap: var(--space-2);
    margin-bottom: var(--space-4);
  }
  .tabs button.active {
    background: var(--accent);
    color: var(--accent-text);
    border-color: var(--accent);
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(var(--tile), 1fr));
    gap: var(--space-4);
  }
  .agrid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(108px, 1fr));
    gap: var(--space-4);
  }
  .artist {
    display: flex;
    flex-direction: column;
    align-items: center;
    text-align: center;
    color: var(--text-primary);
    text-decoration: none;
  }
  .face {
    width: 88px;
    height: 88px;
    border-radius: var(--radius-pill);
    overflow: hidden;
    background: var(--bg-secondary);
    display: grid;
    place-items: center;
    box-shadow: var(--shadow-1);
  }
  .face img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .letter {
    font-size: var(--fs-xl);
    font-weight: var(--weight-bold);
    color: var(--text-secondary);
  }
  .artist .nm {
    margin-top: 0.4rem;
    font-size: var(--fs-sm);
    font-weight: var(--weight-semibold);
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .artist:hover .nm {
    color: var(--accent);
  }
  .empty {
    padding: var(--space-6) 0;
    text-align: center;
  }
</style>
