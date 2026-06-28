<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { Movie, UserSettings } from '../api/types';
  import VideoPlayer from '../video/VideoPlayer.svelte';

  export let params: { id?: string } = {};
  let movie: Movie | null = null;
  let audioTracks: { index: number; language: string; is_default?: boolean }[] = [];
  let langPriority: string[] = ['en'];
  let error = '';

  onMount(async () => {
    try {
      const res = await api.get<{ movie: Movie; audio_tracks: typeof audioTracks }>('/movies/' + params.id);
      movie = res.movie;
      audioTracks = res.audio_tracks ?? [];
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
{#if movie}
  <h1>
    {movie.title}{#if movie.year}
      ({movie.year}){/if}
  </h1>
  {#if params.id}
    <VideoPlayer mediaType="movie" mediaId={params.id} {audioTracks} {langPriority} />
  {/if}
  {#if movie.description}<p class="muted">{movie.description}</p>{/if}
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
