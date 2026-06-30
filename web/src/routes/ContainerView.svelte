<script lang="ts">
  import { api } from '../api/client';
  import type { VideoContainer, VideoItem } from '../api/types';
  import VideoGrid from '../lib/VideoGrid.svelte';

  export let params: { id?: string } = {};

  let container: VideoContainer | null = null;
  let containers: VideoContainer[] = [];
  let items: VideoItem[] = [];
  let error = '';

  let loadedId = '';
  $: if (params.id && params.id !== loadedId) {
    loadedId = params.id;
    void load(params.id);
  }

  async function load(id: string) {
    error = '';
    try {
      const res = await api.get<{
        container: VideoContainer;
        containers: VideoContainer[];
        items: VideoItem[];
      }>('/containers/' + id);
      container = res.container;
      containers = res.containers ?? [];
      items = res.items ?? [];
    } catch (e) {
      error = (e as Error).message;
    }
  }
</script>

{#if error}<p class="err">{error}</p>{/if}
{#if container}
  <h1>{container.title}</h1>
  <VideoGrid {containers} {items} display="grid" />
{/if}

<style>
  .err {
    color: var(--danger);
  }
</style>
