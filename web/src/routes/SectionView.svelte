<script lang="ts">
  import { api } from '../api/client';
  import type { SectionContent, MediaNode } from '../api/types';
  import MediaGrid from '../lib/MediaGrid.svelte';
  import TrackList from '../lib/TrackList.svelte';
  import { audioTracksOf, collectAudioTracks } from '../lib/medianode';
  import { engine } from '../audio/engine';
  import Icon from '../lib/Icon.svelte';

  export let params: { id?: string } = {};

  let content: SectionContent | null = null;
  // Drill path into nested audio folders (podcast → season). A stack, so "back"
  // returns one level, not to the section root.
  let drillStack: MediaNode[] = [];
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
    drillStack = [];
    try {
      const res = await api.get<SectionContent>('/sections/' + id);
      if (my !== reqSeq) return; // a newer navigation superseded this load
      content = res;
      drillStack = [];
      localStorage.setItem('secSeen:' + id, String(Date.now())); // clears the "new" badge
    } catch (e) {
      if (my === reqSeq) error = (e as Error).message;
    }
  }

  // Current level: the section root, or the drilled folder's children.
  $: level = drillStack.length
    ? (drillStack[drillStack.length - 1].children ?? { groups: [], leaves: [] })
    : { groups: content?.groups ?? [], leaves: content?.leaves ?? [] };
  $: display = content?.display ?? 'grid';
  // Play buttons cover nested folders too (whole podcast across its seasons).
  $: levelAudio = collectAudioTracks(level);
  function drillTo(n: MediaNode) {
    drillStack = [...drillStack, n];
  }
  function popTo(depth: number) {
    drillStack = drillStack.slice(0, depth);
  }
  // A pure audio level in list/table layout gets the rich TrackList.
  $: asTrackList =
    level.groups.length === 0 &&
    audioTracksOf(level.leaves).length === level.leaves.length &&
    level.leaves.length > 0 &&
    (display === 'list' || display === 'table_preview');
</script>

{#if error}<p class="err">{error}</p>{/if}
{#if content}
  <h1>{content.title}</h1>

  {#if drillStack.length}
    <nav class="trail">
      <button class="link" on:click={() => popTo(0)}><Icon name="arrow-left" size={14} /> Все папки</button>
      {#each drillStack as g, i (g.title + i)}
        <span class="tsep"><Icon name="chevron-right" size={12} /></span>
        {#if i < drillStack.length - 1}
          <button class="link" on:click={() => popTo(i + 1)}>{g.title}</button>
        {:else}
          <span class="tcur">{g.title}</span>
        {/if}
      {/each}
    </nav>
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
    <MediaGrid groups={level.groups} leaves={level.leaves} {display} onDrill={drillTo} />
  {/if}
{/if}

<style>
  .err {
    color: var(--danger);
  }
  .muted {
    color: var(--text-secondary);
  }
  .trail {
    display: flex;
    align-items: center;
    gap: 0.35rem;
    flex-wrap: wrap;
    margin-bottom: var(--space-2);
  }
  .trail .tsep {
    color: var(--text-secondary);
    display: inline-flex;
    opacity: 0.7;
  }
  .trail .tcur {
    font-weight: var(--weight-semibold);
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
