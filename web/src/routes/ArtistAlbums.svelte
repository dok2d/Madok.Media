<script lang="ts">
  // All albums of one artist as a full grid (the artist page previews a few).
  import { api } from '../api/client';
  import type { Album } from '../api/types';
  import AlbumCard from '../lib/AlbumCard.svelte';
  import Crumbs from '../lib/Crumbs.svelte';

  export let params: { id?: string } = {};

  let albums: Album[] = [];
  let artistName = '';
  let error = '';
  let loading = true;

  let loadedId = '';
  $: if (params.id && params.id !== loadedId) {
    loadedId = params.id;
    void load(params.id);
  }

  async function load(id: string) {
    loading = true;
    try {
      const r = await api.get<{ data: Album[]; artist_name: string }>(`/artists/${id}/albums`);
      if (id !== loadedId) return;
      albums = r.data ?? [];
      artistName = r.artist_name ?? '';
    } catch (e) {
      error = (e as Error).message;
    } finally {
      loading = false;
    }
  }
</script>

<Crumbs
  items={[
    { title: 'Исполнители', href: '#/music/artists' },
    { title: artistName || '…', href: '#/music/artists/' + (params.id ?? '') },
  ]}
  current="Все альбомы"
/>
<h1>Альбомы {#if artistName}— {artistName}{/if} {#if albums.length}<span class="count">{albums.length}</span>{/if}</h1>
{#if error}<p class="err">{error}</p>{/if}

{#if loading}
  <p class="muted">Загрузка…</p>
{:else}
  <div class="grid">
    {#each albums as a (a.id)}
      <AlbumCard id={a.id} title={a.title} artistId={a.artist_id} artistName={a.artist_name} artists={a.artists} year={a.year} />
    {/each}
  </div>
{/if}

<style>
  .count {
    font-size: var(--fs-sm);
    font-weight: 400;
    color: var(--text-secondary);
    margin-left: 0.35rem;
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(var(--tile), 1fr));
    gap: var(--space-4);
  }
</style>
