<script lang="ts">
  import { api } from '../api/client';
  import type { Section, Track, VideoContainer, VideoItem } from '../api/types';
  import TrackList from '../lib/TrackList.svelte';
  import VideoGrid from '../lib/VideoGrid.svelte';
  import { engine } from '../audio/engine';

  export let params: { id?: string } = {};

  let section: Section | null = null;
  let kind: 'video' | 'tracks' = 'video';
  let containers: VideoContainer[] = [];
  let items: VideoItem[] = [];
  let tracks: Track[] = [];
  let error = '';

  let loadedId = '';
  $: if (params.id && params.id !== loadedId) {
    loadedId = params.id;
    void load(params.id);
  }

  async function load(id: string) {
    error = '';
    containers = [];
    items = [];
    tracks = [];
    try {
      const res = await api.get<{
        section: Section;
        kind: 'video' | 'tracks';
        containers?: VideoContainer[];
        items: VideoItem[] | Track[];
      }>('/sections/' + id);
      section = res.section;
      kind = res.kind;
      if (kind === 'tracks') {
        tracks = (res.items as Track[]) ?? [];
      } else {
        containers = res.containers ?? [];
        items = (res.items as VideoItem[]) ?? [];
      }
    } catch (e) {
      error = (e as Error).message;
    }
  }
</script>

{#if error}<p class="err">{error}</p>{/if}
{#if section}
  <h1>{section.name}</h1>

  {#if kind === 'tracks'}
    {#if tracks.length === 0}
      <p class="muted">В этом разделе пока нет треков.</p>
    {:else}
      <div class="actions">
        <button class="primary" on:click={() => engine.playQueue(tracks, 0)}>▶ Воспроизвести</button>
        <button on:click={() => engine.appendToQueue(tracks)}>В очередь</button>
      </div>
      <TrackList {tracks} />
    {/if}
  {:else}
    <VideoGrid {containers} {items} display={section.display_type} />
  {/if}
{/if}

<style>
  .err {
    color: var(--danger);
  }
  .muted {
    color: var(--text-secondary);
  }
  .actions {
    display: flex;
    gap: 0.5rem;
    margin: 0.5rem 0 1rem;
  }
</style>
