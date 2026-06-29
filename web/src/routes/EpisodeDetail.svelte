<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { UserSettings } from '../api/types';
  import VideoPlayer from '../video/VideoPlayer.svelte';

  export let params: { id?: string } = {};
  let title = '';
  let audioTracks: { index: number; language: string; is_default?: boolean }[] = [];
  let langPriority: string[] = ['en'];
  let nextHref = '';
  let prevHref = '';
  let error = '';

  onMount(async () => {
    try {
      const res = await api.get<{
        episode: { title: string };
        audio_tracks: typeof audioTracks;
        next_id?: string;
        prev_id?: string;
      }>('/episodes/' + params.id);
      title = res.episode.title;
      audioTracks = res.audio_tracks ?? [];
      nextHref = res.next_id ? '/video/episodes/' + res.next_id : '';
      prevHref = res.prev_id ? '/video/episodes/' + res.prev_id : '';
      try {
        const s = await api.get<{ settings: UserSettings }>('/users/me/settings');
        langPriority = s.settings?.audio_lang_priority ?? ['en'];
      } catch {
        /* defaults */
      }
    } catch (e) {
      error = (e as Error).message;
    }
  });
</script>

{#if error}<p class="err">{error}</p>{/if}
<h1>{title || 'Эпизод'}</h1>
{#if params.id}
  <div class="bar">
    <button on:click={() => api.download(`/video/download/episode/${params.id}`)}>Скачать</button>
  </div>
  <VideoPlayer mediaType="episode" mediaId={params.id} {audioTracks} {langPriority} {nextHref} {prevHref} />
{/if}

<style>
  .err {
    color: var(--danger);
  }
  .bar {
    margin-bottom: 0.5rem;
  }
</style>
