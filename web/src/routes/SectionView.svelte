<script lang="ts">
  import { querystring } from 'svelte-spa-router';
  import { api } from '../api/client';
  import type { SectionContent, MediaNode } from '../api/types';
  import MediaGrid from '../lib/MediaGrid.svelte';
  import TrackList from '../lib/TrackList.svelte';
  import { audioTracksOf, collectAudioTracks } from '../lib/medianode';
  import { engine } from '../audio/engine';
  import Icon from '../lib/Icon.svelte';
  import Crumbs from '../lib/Crumbs.svelte';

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
      // ?g=<folder> (home-page podcast/audiobook cards) → open drilled into it.
      const g = new URLSearchParams($querystring).get('g');
      if (g) {
        const target = (res.groups ?? []).find((n) => n.title === g);
        if (target) drillStack = [target];
      }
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
  {#if drillStack.length}
    <Crumbs
      items={[
        { title: content.title, onClick: () => popTo(0) },
        ...drillStack.slice(0, -1).map((g, i) => ({ title: g.title, onClick: () => popTo(i + 1) })),
      ]}
      current={drillStack[drillStack.length - 1].title}
    />
    <h1>{drillStack[drillStack.length - 1].title}</h1>
  {:else}
    <h1>{content.title}</h1>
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
  .actions {
    display: flex;
    gap: 0.5rem;
    margin: 0.5rem 0 1rem;
  }
</style>
