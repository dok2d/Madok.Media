<script lang="ts">
  import { api } from '../api/client';
  import type { UserSettings, VideoItem } from '../api/types';
  import VideoPlayer from '../video/VideoPlayer.svelte';

  export let params: { id?: string } = {};

  let item: VideoItem | null = null;
  let audioTracks: { index: number; language: string; is_default?: boolean }[] = [];
  let langPriority: string[] = ['en'];
  let nextHref = '';
  let prevHref = '';
  let error = '';

  // Reload metadata when the id changes; the player switches source in place.
  let loadedId = '';
  $: if (params.id && params.id !== loadedId) {
    loadedId = params.id;
    void load(params.id);
  }

  async function load(id: string) {
    error = '';
    try {
      const res = await api.get<{
        item: VideoItem;
        audio_tracks: typeof audioTracks;
        next_id?: string;
        prev_id?: string;
      }>('/items/' + id);
      item = res.item;
      audioTracks = res.audio_tracks ?? [];
      nextHref = res.next_id ? '/video/items/' + res.next_id : '';
      prevHref = res.prev_id ? '/video/items/' + res.prev_id : '';
      try {
        const s = await api.get<{ settings: UserSettings }>('/users/me/settings');
        langPriority = s.settings?.audio_lang_priority ?? ['en'];
      } catch {
        /* defaults */
      }
    } catch (e) {
      error = (e as Error).message;
    }
  }
</script>

{#if error}<p class="err">{error}</p>{/if}
{#if item && params.id}
  <h1>{item.title}{#if item.year} ({item.year}){/if}</h1>
  <VideoPlayer
    mediaType="item"
    mediaId={params.id}
    {audioTracks}
    {langPriority}
    {nextHref}
    {prevHref}
    totalDuration={item.duration_seconds ?? 0}
  />
  {#if item.description}<p class="muted">{item.description}</p>{/if}
{/if}

<style>
  .err {
    color: var(--danger);
  }
  .muted {
    color: var(--text-secondary);
    margin-top: 1rem;
  }
</style>
