<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { ListResponse, Movie } from '../api/types';
  import Pager from '../lib/Pager.svelte';
  import VideoCard from '../lib/VideoCard.svelte';

  export let params: { channel?: string } = {};
  $: channel = decodeURIComponent(params.channel ?? '');

  const LIMIT = 60;
  let videos: Movie[] = [];
  let page = 0;
  let total = 0;
  let error = '';

  async function load() {
    try {
      const res = await api.get<ListResponse<Movie>>('/web/videos', {
        channel,
        limit: LIMIT,
        offset: page * LIMIT,
      });
      videos = res.data ?? [];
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

<p><a href="#/video/web">← Каналы</a></p>
<h1>{channel}</h1>
{#if error}<p class="err">{error}</p>{/if}
<div class="grid">
  {#each videos as v (v.id)}
    <VideoCard id={v.id} title={v.title} hasPoster={!!v.poster_path} />
  {/each}
</div>
<Pager {page} limit={LIMIT} {total} on:page={onPage} />

<style>
  .err {
    color: var(--danger);
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
    gap: 1rem;
  }
</style>
