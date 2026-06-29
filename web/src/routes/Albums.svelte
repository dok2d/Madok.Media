<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { ListResponse, Album } from '../api/types';
  import Pager from '../lib/Pager.svelte';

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
<ul class="grid">
  {#each albums as a}
    <li>
      <a href={'#/music/albums/' + a.id}>{a.title}</a><br />
      {#if a.artist_id}<a class="muted" href={'#/music/artists/' + a.artist_id}>{a.artist_name ?? ''}</a
        >{:else}<span class="muted">{a.artist_name ?? ''}</span>{/if}
    </li>
  {/each}
</ul>
<Pager {page} limit={LIMIT} {total} on:page={onPage} />

<style>
  .err {
    color: var(--danger);
  }
  .muted {
    color: var(--text-secondary);
    font-size: 0.85rem;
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
