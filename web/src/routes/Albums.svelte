<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { ListResponse, Album } from '../api/types';
  import Pager from '../lib/Pager.svelte';
  import AlbumCard from '../lib/AlbumCard.svelte';

  const LIMIT = 60;
  let albums: Album[] = [];
  let page = 0;
  let total = 0;
  let error = '';
  async function load() {
    try {
      const res = await api.get<ListResponse<Album>>('/albums', { limit: LIMIT, offset: page * LIMIT });
      albums = res.data ?? [];
      total = res.total ?? 0;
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

<h1>Альбомы</h1>
{#if error}<p class="err">{error}</p>{/if}
<div class="grid">
  {#each albums as a (a.id)}
    <AlbumCard id={a.id} title={a.title} artistId={a.artist_id} artistName={a.artist_name} artists={a.artists} year={a.year} />
  {/each}
</div>
<Pager {page} limit={LIMIT} {total} on:page={onPage} />

<style>
  .err {
    color: var(--danger);
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(180px, 1fr));
    gap: 1rem;
  }
</style>
