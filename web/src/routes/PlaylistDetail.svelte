<script lang="ts">
  import { onMount } from 'svelte';
  import { push } from 'svelte-spa-router';
  import { api } from '../api/client';
  import type { Track } from '../api/types';
  import { engine } from '../audio/engine';
  import TrackList from '../lib/TrackList.svelte';
  import { confirmModal, promptModal } from '../lib/modal';
  import { clickOutside } from '../lib/clickOutside';

  export let params: { id?: string } = {};

  let showMenu = false;

  interface PL {
    id: string;
    name: string;
    cover_path?: string;
    is_smart?: boolean;
  }
  let pl: PL | null = null;
  let tracks: Track[] = [];
  let editable = false;
  let error = '';
  let editingName = false;
  let nameDraft = '';

  async function load() {
    try {
      const res = await api.get<{ playlist: PL; tracks: Track[]; editable: boolean }>(
        '/playlists/' + params.id,
      );
      pl = res.playlist;
      tracks = res.tracks ?? [];
      editable = res.editable;
      nameDraft = pl.name;
    } catch (e) {
      error = (e as Error).message;
    }
  }

  async function saveName() {
    editingName = false;
    if (pl && nameDraft.trim() && nameDraft !== pl.name) {
      await api.patch('/playlists/' + pl.id, { name: nameDraft.trim() });
      pl.name = nameDraft.trim();
    }
  }

  async function remove() {
    if (!pl || !(await confirmModal('Удалить плейлист?', { ok: 'Удалить', danger: true }))) return;
    await api.del('/playlists/' + pl.id);
    push('/playlists');
  }

  async function share() {
    const userId = await promptModal('ID пользователя для шаринга:');
    if (userId && pl) await api.post(`/playlists/${pl.id}/share`, { user_ids: [userId] });
  }

  async function freeze() {
    if (
      !pl ||
      !(await confirmModal(
        'Текущий список треков будет зафиксирован. Правила больше не применяются. Продолжить?',
        { ok: 'Зафиксировать' },
      ))
    )
      return;
    await api.post(`/playlists/${pl.id}/freeze`);
    await load();
  }

  // Cover upload (multipart) — re-loads to refresh the image.
  let coverInput: HTMLInputElement;
  async function uploadCover(e: Event) {
    const file = (e.target as HTMLInputElement).files?.[0];
    if (!file || !pl) return;
    const fd = new FormData();
    fd.append('cover', file);
    await fetch(`/api/v1/playlists/${pl.id}/cover`, { method: 'POST', body: fd, credentials: 'include' });
    coverVer = Date.now(); // cache-bust
  }
  let coverVer = 0;

  function exportUrl(): string {
    return `/api/v1/playlists/${params.id}/export?format=txt`;
  }

  function playAll() {
    engine.playQueue(tracks, 0);
  }
  function shuffleAll() {
    engine.playQueue(tracks, 0);
    engine.toggleShuffle();
  }

  onMount(load);
</script>

{#if error}<p class="err">{error}</p>{/if}
{#if pl}
  <div class="head">
    {#if pl.cover_path}<img
        class="cover"
        src={`/api/v1/covers/${pl.cover_path}?size=512${coverVer ? '&v=' + coverVer : ''}`}
        alt=""
      />{/if}
    <div>
      {#if editingName && editable}
        <input
          bind:value={nameDraft}
          on:blur={saveName}
          on:keydown={(e) => e.key === 'Enter' && saveName()}
        />
      {:else}
        <h1 on:dblclick={() => editable && (editingName = true)}>
          {#if pl.is_smart}🪄
          {/if}{pl.name}
        </h1>
      {/if}
      <p class="muted">
        {tracks.length} трек(ов){#if pl.is_smart}
          · пересчитывается автоматически{/if}
      </p>
      <div class="actions">
        <button class="primary" on:click={playAll} disabled={!tracks.length}>▶ Воспроизвести</button>
        <button on:click={shuffleAll} disabled={!tracks.length}>🔀 Перемешать</button>
        <div class="menuwrap">
          <button on:click={() => (showMenu = !showMenu)}>Ещё ▾</button>
          {#if showMenu}
            <div class="menu card" use:clickOutside={() => (showMenu = false)}>
              <button
                on:click={() => { pl && api.download(`/playlists/${pl.id}/download`); showMenu = false; }}
                disabled={!tracks.length}>Скачать</button
              >
              <a class="mi" href={exportUrl()} download on:click={() => (showMenu = false)}>Экспорт</a>
              {#if editable}
                {#if pl.is_smart}<button on:click={() => { showMenu = false; freeze(); }}>Заморозить</button>{/if}
                <button on:click={() => { showMenu = false; editingName = true; }}>Переименовать</button>
                <button on:click={() => { showMenu = false; coverInput.click(); }}>Обложка…</button>
                <button on:click={() => { showMenu = false; share(); }}>Поделиться</button>
                <button class="danger" on:click={() => { showMenu = false; remove(); }}>Удалить</button>
              {/if}
            </div>
          {/if}
        </div>
        {#if editable}
          <input
            type="file"
            accept="image/*"
            bind:this={coverInput}
            on:change={uploadCover}
            style="display:none"
          />
        {/if}
      </div>
    </div>
  </div>

  <TrackList {tracks} compact context={{ type: 'playlist', id: pl.id }} on:changed={load} />
{/if}

<style>
  .err {
    color: var(--danger);
  }
  .muted {
    color: var(--text-secondary);
  }
  .head {
    display: flex;
    gap: 1rem;
    align-items: flex-end;
    margin-bottom: 1rem;
  }
  .cover {
    width: 160px;
    height: 160px;
    border-radius: 8px;
    object-fit: cover;
    flex: 0 0 auto;
  }
  .actions {
    display: flex;
    gap: 0.5rem;
    margin-top: 0.5rem;
    align-items: center;
    flex-wrap: wrap;
  }
  /* Phones / TV: stack the header so the cover, title and action row don't cram. */
  @media (max-width: 600px) {
    .head {
      flex-direction: column;
      align-items: flex-start;
    }
    .cover {
      width: 120px;
      height: 120px;
    }
  }
  .menuwrap {
    position: relative;
  }
  .menu {
    position: absolute;
    top: 100%;
    left: 0;
    z-index: 10;
    display: flex;
    flex-direction: column;
    min-width: 180px;
    padding: 0.25rem;
  }
  .menu button,
  .menu .mi {
    text-align: left;
    background: none;
    border: none;
    padding: 0.4rem 0.5rem;
    color: var(--text-primary);
    cursor: pointer;
    border-radius: 4px;
    text-decoration: none;
    display: block;
  }
  .menu button:hover,
  .menu .mi:hover {
    background: var(--bg-secondary);
  }
  .danger {
    color: var(--danger);
  }
</style>
