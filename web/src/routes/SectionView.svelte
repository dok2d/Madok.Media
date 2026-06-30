<script lang="ts">
  import { api } from '../api/client';
  import type { Section, Track, VideoContainer, VideoItem } from '../api/types';
  import TrackList from '../lib/TrackList.svelte';
  import VideoGrid from '../lib/VideoGrid.svelte';
  import Card from '../lib/Card.svelte';
  import { engine } from '../audio/engine';

  export let params: { id?: string } = {};

  interface TrackGroup {
    name: string;
    cover_id?: string;
    tracks: Track[];
  }

  let section: Section | null = null;
  let kind: 'video' | 'tracks' | 'track_groups' = 'video';
  let containers: VideoContainer[] = [];
  let items: VideoItem[] = [];
  let tracks: Track[] = [];
  let groups: TrackGroup[] = [];
  let activeGroup: TrackGroup | null = null;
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
    groups = [];
    activeGroup = null;
    try {
      const res = await api.get<{
        section: Section;
        kind: 'video' | 'tracks' | 'track_groups';
        containers?: VideoContainer[];
        items?: VideoItem[] | Track[];
        groups?: TrackGroup[];
      }>('/sections/' + id);
      section = res.section;
      kind = res.kind;
      if (kind === 'tracks') {
        tracks = (res.items as Track[]) ?? [];
      } else if (kind === 'track_groups') {
        groups = res.groups ?? [];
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
  {:else if kind === 'track_groups'}
    {#if activeGroup}
      <button class="link" on:click={() => (activeGroup = null)}>← Все папки</button>
      <h2>{activeGroup.name || 'Без папки'}</h2>
      <div class="actions">
        <button class="primary" on:click={() => activeGroup && engine.playQueue(activeGroup.tracks, 0)}
          >▶ Воспроизвести</button
        >
        <button on:click={() => activeGroup && engine.appendToQueue(activeGroup.tracks)}>В очередь</button>
      </div>
      <TrackList tracks={activeGroup.tracks} />
    {:else if groups.length === 0}
      <p class="muted">В этом разделе пока нет треков.</p>
    {:else}
      <div class="grid">
        {#each groups as g (g.name)}
          <Card
            title={g.name || 'Без папки'}
            subtitle={`${g.tracks.length} ${g.tracks.length === 1 ? 'трек' : 'треков'}`}
            cover={g.cover_id ? `/api/v1/covers/${g.cover_id}?size=512` : undefined}
            onClick={() => (activeGroup = g)}
          />
        {/each}
      </div>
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
  .grid {
    display: flex;
    flex-wrap: wrap;
    gap: 1rem;
  }
  .link {
    background: none;
    border: none;
    color: var(--text-secondary);
    cursor: pointer;
    padding: 0;
    margin-bottom: 0.5rem;
  }
  .link:hover {
    color: var(--accent);
  }
</style>
