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
  import { user } from '../stores/auth';
  import { alertModal } from '../lib/modal';

  export let params: { id?: string } = {};
  $: isAdmin = $user?.role === 'admin';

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
      const qs = new URLSearchParams($querystring);
      const g = qs.get('g');
      if (g) {
        const target = (res.groups ?? []).find((n) => n.title === g);
        if (target) drillStack = [target];
      }
      // ?group=<franchise> (franchise page «Добавить фильмы…») → grouping mode
      // with the name prefilled: tick movies and save into the SAME franchise.
      const gr = qs.get('group');
      if (gr && isAdmin) {
        grouping = true;
        groupName = gr;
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

  // Client-side title filter over the current level (all nodes are already
  // loaded, so no extra requests).
  let filter = '';
  $: fl = filter.trim().toLowerCase();
  $: shownGroups = fl ? level.groups.filter((n) => n.title.toLowerCase().includes(fl)) : level.groups;
  $: shownLeaves = fl ? level.leaves.filter((n) => n.title.toLowerCase().includes(fl)) : level.leaves;
  $: levelCount = level.groups.length + level.leaves.length;

  // Admin franchise grouping (video sections): tick items, name the franchise.
  $: isVideo = content?.section?.domain === 'video';
  let grouping = false;
  let picked = new Set<string>();
  let groupName = '';
  let groupBusy = false;
  function togglePick(n: MediaNode) {
    if (!n.id) return;
    if (picked.has(n.id)) picked.delete(n.id);
    else picked.add(n.id);
    picked = picked;
  }
  async function createFranchise() {
    const name = groupName.trim();
    if (!name || !picked.size || groupBusy) return;
    groupBusy = true;
    try {
      await api.post('/admin/franchises', { title: name, item_ids: [...picked] });
      grouping = false;
      picked = new Set();
      groupName = '';
      if (loadedId) await load(loadedId);
    } catch (e) {
      await alertModal('Ошибка: ' + (e as Error).message);
    } finally {
      groupBusy = false;
    }
  }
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
    <div class="head">
      <h1>{content.title} {#if levelCount}<span class="count">{levelCount}</span>{/if}</h1>
      <div class="tools">
        {#if levelCount > 8}
          <input type="search" placeholder="Фильтр по названию" bind:value={filter} />
        {/if}
        {#if isAdmin && isVideo}
          <button class:on={grouping} on:click={() => { grouping = !grouping; picked = new Set(); }}>
            {grouping ? 'Отменить' : 'Группировать'}
          </button>
        {/if}
      </div>
    </div>
  {/if}
  {#if grouping}
    <div class="groupbar card">
      <span class="muted">Отметьте фильмы одной франшизы ({picked.size})</span>
      <input placeholder="Название франшизы" bind:value={groupName} list="franchise-names" />
      <datalist id="franchise-names">
        {#each (content?.groups ?? []).filter((n) => n.target === 'franchise') as f (f.id)}
          <option value={f.title}></option>
        {/each}
      </datalist>
      <button class="primary" on:click={createFranchise} disabled={!groupName.trim() || !picked.size || groupBusy}>
        {groupBusy ? 'Сохранение…' : 'Собрать во франшизу'}
      </button>
    </div>
  {/if}

  {#if level.groups.length === 0 && level.leaves.length === 0}
    <p class="muted">В этом разделе пока пусто.</p>
  {:else if fl && shownGroups.length === 0 && shownLeaves.length === 0}
    <p class="muted">По фильтру «{filter}» ничего не найдено.</p>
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
    <MediaGrid
      groups={shownGroups}
      leaves={shownLeaves}
      {display}
      onDrill={drillTo}
      selectable={grouping}
      selected={picked}
      onToggleSelect={togglePick}
    />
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
  .head {
    display: flex;
    justify-content: space-between;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--space-2);
    margin-bottom: var(--space-3);
  }
  .head h1 {
    margin: 0;
  }
  .count {
    font-size: var(--fs-sm);
    font-weight: 400;
    color: var(--text-secondary);
    margin-left: 0.35rem;
  }
  .tools {
    display: flex;
    gap: var(--space-2);
    align-items: center;
    flex-wrap: wrap;
  }
  .tools input[type='search'] {
    min-width: 13rem;
  }
  .tools button.on {
    background: var(--accent);
    color: var(--accent-text);
    border-color: var(--accent);
  }
  .groupbar {
    display: flex;
    align-items: center;
    gap: var(--space-3);
    flex-wrap: wrap;
    margin: var(--space-3) 0;
    padding: var(--space-2) var(--space-3);
  }
  .groupbar input {
    min-width: 16rem;
  }
</style>
