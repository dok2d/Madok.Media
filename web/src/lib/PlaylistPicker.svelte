<script lang="ts">
  // Playlist picker modal: with many playlists a flat dropdown list becomes
  // unusable, so adding to a playlist opens this searchable, scrollable picker
  // with inline "create new" at the top.
  import { createEventDispatcher, onMount } from 'svelte';
  import { api } from '../api/client';
  import Modal from './Modal.svelte';
  import Icon from './Icon.svelte';

  const dispatch = createEventDispatcher<{ pick: { id: string; name: string }; close: void }>();

  // When picking a destination for one specific track, playlists that already
  // contain it get a check mark (adding again stays possible).
  export let trackId: string | undefined = undefined;

  interface PL {
    id: string;
    name: string;
    is_smart?: boolean;
    track_count?: number;
    has_track?: boolean;
  }
  let playlists: PL[] = [];
  let loading = true;
  let error = '';
  let filter = '';
  let newName = '';
  let creating = false;
  let filterInput: HTMLInputElement;

  onMount(async () => {
    try {
      const res = await api.get<{ data: PL[] }>('/playlists', trackId ? { has_track: trackId } : undefined);
      // Smart playlists are rule-driven — you can't add a track by hand.
      playlists = (res.data ?? []).filter((p) => !p.is_smart);
    } catch (e) {
      error = (e as Error).message;
    } finally {
      loading = false;
      filterInput?.focus();
    }
  });

  $: shown = filter.trim()
    ? playlists.filter((p) => p.name.toLowerCase().includes(filter.trim().toLowerCase()))
    : playlists;

  async function createAndPick() {
    const name = newName.trim();
    if (!name || creating) return;
    creating = true;
    try {
      const res = await api.post<{ id: string }>('/playlists', { name });
      dispatch('pick', { id: res.id, name });
    } catch (e) {
      error = (e as Error).message;
      creating = false;
    }
  }
</script>

<Modal title="В плейлист" width="400px" on:close={() => dispatch('close')}>
  <input
    bind:this={filterInput}
    type="search"
    placeholder="Найти плейлист"
    bind:value={filter}
    on:keydown={(e) => e.key === 'Enter' && shown.length === 1 && dispatch('pick', shown[0])}
  />

  <div class="list">
    {#if loading}
      <p class="muted">Загрузка…</p>
    {:else if error}
      <p class="err">{error}</p>
    {:else if !shown.length}
      <p class="muted">{filter ? 'Ничего не найдено.' : 'Плейлистов пока нет — создайте первый ниже.'}</p>
    {:else}
      {#each shown as p (p.id)}
        <button class="row" on:click={() => dispatch('pick', p)}>
          <Icon name="list-music" size={15} />
          <span class="nm">{p.name}</span>
          {#if p.has_track}<span class="have" title="Трек уже есть в этом плейлисте"><Icon name="check" size={13} /> есть</span>{/if}
          {#if p.track_count != null}<span class="cnt muted">{p.track_count}</span>{/if}
        </button>
      {/each}
    {/if}
  </div>

  <form class="create" on:submit|preventDefault={createAndPick}>
    <input placeholder="Новый плейлист" bind:value={newName} />
    <button class="primary" type="submit" disabled={!newName.trim() || creating}>
      <Icon name="plus" size={14} /> Создать
    </button>
  </form>
</Modal>

<style>
  .list {
    max-height: min(320px, 45vh);
    overflow-y: auto;
    display: flex;
    flex-direction: column;
    gap: 2px;
    margin: var(--space-2) 0;
  }
  .row {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    text-align: left;
    background: none;
    border: none;
    padding: 0.5rem 0.6rem;
    border-radius: var(--radius-xs);
    color: var(--text-primary);
    width: 100%;
  }
  .row:hover {
    background: var(--bg-secondary);
  }
  .row .nm {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .row .cnt {
    font-size: var(--fs-xs);
  }
  .row .have {
    display: inline-flex;
    align-items: center;
    gap: 0.2rem;
    flex: 0 0 auto;
    font-size: var(--fs-xs);
    color: var(--success);
  }
  .create {
    display: flex;
    gap: var(--space-2);
    border-top: 1px solid var(--border);
    padding-top: var(--space-3);
  }
  .create input {
    flex: 1;
    min-width: 0;
  }
  .create button {
    white-space: nowrap;
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
  }
</style>
