<script lang="ts">
  import { api } from '../api/client';
  import type { SectionContent, MediaNode } from '../api/types';
  import MediaGrid from '../lib/MediaGrid.svelte';
  import TrackList from '../lib/TrackList.svelte';
  import { audioTracksOf } from '../lib/medianode';
  import { engine } from '../audio/engine';
  import Icon from '../lib/Icon.svelte';

  export let params: { id?: string } = {};

  let content: SectionContent | null = null;
  let activeGroup: MediaNode | null = null; // drilled-into audio folder, if any
  let error = '';

  let loadedId = '';
  $: if (params.id && params.id !== loadedId) {
    loadedId = params.id;
    void load(params.id);
  }

  let reqSeq = 0;
  async function load(id: string) {
    const my = ++reqSeq;
    error = '';
    content = null;
    activeGroup = null;
    try {
      const res = await api.get<SectionContent>('/sections/' + id);
      if (my !== reqSeq) return; // a newer navigation superseded this load
      content = res;
    } catch (e) {
      if (my === reqSeq) error = (e as Error).message;
    }
  }

  // Current level: the section root, or a drilled audio folder's children.
  $: level = activeGroup?.children ?? {
    groups: content?.groups ?? [],
    leaves: content?.leaves ?? [],
  };
  $: display = content?.display ?? 'grid';
  $: levelAudio = audioTracksOf(level.leaves);
  // A pure audio level in list/table layout gets the rich TrackList.
  $: asTrackList =
    level.groups.length === 0 &&
    levelAudio.length === level.leaves.length &&
    levelAudio.length > 0 &&
    (display === 'list' || display === 'table_preview');
</script>

{#if error}<p class="err">{error}</p>{/if}
{#if content}
  <h1>{content.title}</h1>

  {#if activeGroup}
    <button class="link" on:click={() => (activeGroup = null)}><Icon name="arrow-left" size={14} /> Все папки</button>
    <h2>{activeGroup.title}</h2>
  {/if}

  {#if level.groups.length === 0 && level.leaves.length === 0}
    <p class="muted">В этом разделе пока пусто.</p>
  {:else if asTrackList}
    <div class="actions">
      <button class="primary" on:click={() => engine.playQueue(levelAudio, 0)}><Icon name="play" size={14} /> Воспроизвести</button>
      <button on:click={() => engine.appendToQueue(levelAudio)}>В очередь</button>
    </div>
    <TrackList tracks={levelAudio} />
  {:else}
    {#if levelAudio.length}
      <div class="actions">
        <button class="primary" on:click={() => engine.playQueue(levelAudio, 0)}><Icon name="play" size={14} /> Воспроизвести</button>
        <button on:click={() => engine.appendToQueue(levelAudio)}>В очередь</button>
      </div>
    {/if}
    <MediaGrid groups={level.groups} leaves={level.leaves} {display} onDrill={(n) => (activeGroup = n)} />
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
