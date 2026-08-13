<script lang="ts">
  import { onPasteImage } from '../lib/pasteImage';
  import ImagePickModal from '../lib/ImagePickModal.svelte';
  import { coverFallback } from '../lib/coverFallback';
  import { push } from 'svelte-spa-router';
  import { api } from '../api/client';
  import type { Track } from '../api/types';
  import { engine } from '../audio/engine';
  import TrackList from '../lib/TrackList.svelte';
  import { confirmModal, promptModal } from '../lib/modal';
  import Menu from '../lib/Menu.svelte';
  import Icon from '../lib/Icon.svelte';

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
  let liked = false;
  let error = '';
  let editingName = false;
  let nameDraft = '';

  async function load() {
    try {
      const res = await api.get<{ playlist: PL; tracks: Track[]; editable: boolean; liked?: boolean }>(
        '/playlists/' + params.id,
      );
      pl = res.playlist;
      tracks = res.tracks ?? [];
      editable = res.editable;
      liked = res.liked ?? false;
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
  let showPick = false;
  async function uploadCoverFile(file: File) {
    if (!pl) return;
    const fd = new FormData();
    fd.append('cover', file);
    await fetch(`/api/v1/playlists/${pl.id}/cover`, { method: 'POST', body: fd, credentials: 'include' });
    coverVer = Date.now(); // cache-bust
  }
  let coverVer = 0;

  function exportUrl(): string {
    return `/api/v1/playlists/${params.id}/export?format=txt`;
  }

  async function toggleLike() {
    if (!pl) return;
    liked = !liked;
    try {
      if (liked) await api.post(`/playlists/${pl.id}/like`);
      else await api.del(`/playlists/${pl.id}/like`);
    } catch {
      liked = !liked;
    }
  }
  function playAll() {
    engine.playQueue(tracks, 0);
  }
  // Перетаскивание строк в TrackList уже поменяло локальный порядок —
  // фиксируем его на сервере; не сохранилось — перечитываем фактический.
  async function saveOrder(ids: string[]) {
    if (!pl) return;
    // TrackList менял свою копию prop — переставляем и родительский список,
    // чтобы «Воспроизвести» сразу играл в новом порядке.
    const byId = new Map(tracks.map((t) => [t.id, t]));
    tracks = ids.map((tid) => byId.get(tid)).filter((t): t is Track => !!t);
    try {
      await api.put(`/playlists/${pl.id}/tracks/order`, { track_ids: ids });
    } catch {
      await load();
    }
  }
  function shuffleAll() {
    // Случайный стартовый трек: playQueue(…, 0)+shuffleRest фиксировал первым
    // всегда трек №1 — «Перемешать» звучало детерминированно.
    const start = tracks.length ? Math.floor(Math.random() * tracks.length) : 0;
    engine.playQueue(tracks, start);
    engine.toggleShuffle();
  }

  // Load on param change (router reuses the component between playlists).
  let loadedId = '';
  $: if (params.id && params.id !== loadedId) {
    loadedId = params.id;
    void load();
  }

  import { onMount as __om } from 'svelte';
  __om(() =>
    onPasteImage((f) => void uploadCoverFile(f), {
      confirm: 'Установить изображение из буфера обложкой плейлиста?',
      when: () => editable,
    }),
  );
</script>

{#if error}<p class="err">{error}</p>{/if}
{#if pl}
  <div class="head">
    {#if pl.cover_path}<img
        class="cover"
        src={`/api/v1/covers/${pl.cover_path}?size=512${coverVer ? '&v=' + coverVer : ''}`}
        alt=""
        use:coverFallback={'playlist'}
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
          {#if pl.is_smart}<Icon name="sparkles" size={20} />
          {/if}{pl.name}
        </h1>
      {/if}
      <p class="muted">
        {tracks.length} трек(ов){#if pl.is_smart}
          · пересчитывается автоматически{/if}
      </p>
      <div class="actions">
        <button class="primary" on:click={playAll} disabled={!tracks.length}><Icon name="play" size={14} /> Воспроизвести</button>
        <button on:click={shuffleAll} disabled={!tracks.length}><Icon name="shuffle" size={14} /> Перемешать</button>
        <button
          class="likebtn"
          class:on={liked}
          title="Треки лайкнутого плейлиста участвуют в подборках (волна, топ жанров, плейлист дня)"
          on:click={toggleLike}><Icon name="heart" size={14} /> {liked ? 'В любимых' : 'Лайк'}</button
        >
        <div class="menuwrap">
          <button on:click={() => (showMenu = !showMenu)}>Ещё <Icon name="chevron-down" size={14} /></button>
          {#if showMenu}
            <Menu align="left" on:close={() => (showMenu = false)}>
              <button
                on:click={() => { pl && api.download(`/playlists/${pl.id}/download`); showMenu = false; }}
                disabled={!tracks.length}>Скачать</button
              >
              <a class="mi" href={exportUrl()} download on:click={() => (showMenu = false)}>Экспорт</a>
              {#if editable}
                {#if pl.is_smart}<button on:click={() => { showMenu = false; freeze(); }}>Заморозить</button>{/if}
                <button on:click={() => { showMenu = false; editingName = true; }}>Переименовать</button>
                <button on:click={() => { showMenu = false; showPick = true; }}>Обложка…</button>
                <button on:click={() => { showMenu = false; share(); }}>Поделиться</button>
                <button class="danger" on:click={() => { showMenu = false; remove(); }}>Удалить</button>
              {/if}
            </Menu>
          {/if}
        </div>
      </div>
    </div>
  </div>

  <TrackList
    {tracks}
    compact
    context={{ type: 'playlist', id: pl.id }}
    reorderable={editable && !pl.is_smart}
    on:changed={load}
    on:reorder={(e) => saveOrder(e.detail)}
  />
{/if}

{#if showPick}
  <ImagePickModal
    title="Обложка плейлиста"
    on:close={() => (showPick = false)}
    on:pick={(e) => {
      showPick = false;
      void uploadCoverFile(e.detail);
    }}
  />
{/if}

<style>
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
  .likebtn.on {
    color: var(--accent);
    border-color: var(--accent);
  }
  .likebtn.on :global(svg) {
    fill: currentColor;
  }
</style>
