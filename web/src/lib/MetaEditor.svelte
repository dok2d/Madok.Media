<script lang="ts">
  import { onMount, createEventDispatcher } from 'svelte';
  import { api } from '../api/client';
  import { engine } from '../audio/engine';
  import { push } from 'svelte-spa-router';
  import type { Track } from '../api/types';

  export let path: string;

  interface Item {
    id: string;
    kind: 'track' | 'movie' | 'episode';
    path: string;
    title: string;
    artist: string;
    album: string;
    genre: string;
    year: number;
    track_no: number;
    disc_no: number;
    description: string;
  }

  const dispatch = createEventDispatcher<{ close: void }>();
  let items: Item[] = [];
  let loading = true;
  let error = '';
  let saving = false;

  // bulk fields (empty = don't change)
  let bArtist = '';
  let bAlbum = '';
  let bGenre = '';
  let bYear = '';
  let bDescription = '';
  // Show the bulk fields that match the folder's content type.
  $: hasTracks = items.some((i) => i.kind === 'track');
  $: hasVideos = items.some((i) => i.kind !== 'track');

  onMount(async () => {
    try {
      items = (await api.get<{ items: Item[] }>('/admin/scan/items', { path })).items ?? [];
    } catch (e) {
      error = (e as Error).message;
    } finally {
      loading = false;
    }
  });

  function applyBulk() {
    items = items.map((it) => {
      const n = { ...it };
      if (bYear) n.year = Number(bYear) || n.year;
      if (it.kind === 'track') {
        if (bArtist) n.artist = bArtist;
        if (bAlbum) n.album = bAlbum;
        if (bGenre) n.genre = bGenre;
      } else if (bDescription) {
        n.description = bDescription;
      }
      return n;
    });
  }

  async function saveItem(it: Item) {
    if (it.kind === 'track') {
      await api.put(`/admin/tracks/${it.id}`, {
        title: it.title,
        artist: it.artist,
        album: it.album,
        genre: it.genre,
        year: Number(it.year) || 0,
        track_no: Number(it.track_no) || 0,
        disc_no: Number(it.disc_no) || 0,
      });
    } else if (it.kind === 'movie') {
      await api.put(`/admin/movies/${it.id}`, {
        title: it.title,
        year: Number(it.year) || 0,
        description: it.description,
      });
    } else {
      await api.put(`/admin/episodes/${it.id}`, { title: it.title, description: it.description });
    }
  }

  async function saveAll() {
    saving = true;
    error = '';
    try {
      for (const it of items) await saveItem(it);
    } catch (e) {
      error = (e as Error).message;
    } finally {
      saving = false;
    }
  }

  function play(it: Item) {
    if (it.kind === 'track') {
      void engine.playQueue([{ id: it.id, title: it.title, artist_name: it.artist } as Track], 0);
    } else if (it.kind === 'movie') {
      dispatch('close');
      push('/video/movies/' + it.id);
    } else {
      dispatch('close');
      push('/video/episodes/' + it.id);
    }
  }
</script>

<div class="overlay" on:click|self={() => dispatch('close')} role="presentation">
  <div class="modal card" role="dialog" aria-modal="true">
    <div class="head">
      <h3>Редактирование меты — {path}</h3>
      <button class="link" on:click={() => dispatch('close')}>✕</button>
    </div>
    {#if error}<p class="err">{error}</p>{/if}

    <details class="bulk">
      <summary>Массовое редактирование (применить ко всем)</summary>
      <div class="bulkfields">
        {#if hasTracks}
          <label>Исполнитель <input bind:value={bArtist} placeholder="не менять" /></label>
          <label>Альбом <input bind:value={bAlbum} placeholder="не менять" /></label>
          <label>Жанр <input bind:value={bGenre} placeholder="не менять" /></label>
        {/if}
        {#if hasVideos}
          <label>Описание <input bind:value={bDescription} placeholder="не менять" /></label>
        {/if}
        <label>Год <input bind:value={bYear} placeholder="не менять" type="number" /></label>
        <button on:click={applyBulk}>Применить к списку</button>
      </div>
      <p class="muted">Заполненные поля проставятся всем элементам списка ниже. Затем нажмите «Сохранить всё».</p>
    </details>

    {#if loading}
      <p class="muted">Загрузка…</p>
    {:else if items.length === 0}
      <p class="muted">В этой папке нет файлов в базе.</p>
    {:else}
      <div class="list">
        {#each items as it (it.id)}
          <div class="item">
            <button class="play" title="Воспроизвести" on:click={() => play(it)}>▶</button>
            <div class="fields">
              <input class="title" bind:value={it.title} placeholder="Название" />
              {#if it.kind === 'track'}
                <input bind:value={it.artist} placeholder="Исполнитель" />
                <input bind:value={it.album} placeholder="Альбом" />
                <input bind:value={it.genre} placeholder="Жанр" />
                <input class="num" bind:value={it.year} type="number" placeholder="Год" />
                <input class="num" bind:value={it.track_no} type="number" placeholder="№" />
                <input class="num" bind:value={it.disc_no} type="number" placeholder="Диск" />
              {:else}
                {#if it.kind === 'movie'}
                  <input class="num" bind:value={it.year} type="number" placeholder="Год" />
                {/if}
                <input bind:value={it.description} placeholder="Описание" />
              {/if}
              <span class="kind muted">{it.kind}</span>
            </div>
          </div>
        {/each}
      </div>
      <div class="actions">
        <button class="primary" on:click={saveAll} disabled={saving}>
          {saving ? 'Сохранение…' : 'Сохранить всё'}
        </button>
        <button on:click={() => dispatch('close')}>Закрыть</button>
      </div>
    {/if}
  </div>
</div>

<style>
  .overlay {
    position: fixed;
    inset: 0;
    background: rgba(0, 0, 0, 0.5);
    display: flex;
    align-items: center;
    justify-content: center;
    z-index: 100;
  }
  .modal {
    width: min(900px, 95vw);
    max-height: 90vh;
    overflow: auto;
    padding: 1rem;
  }
  .head {
    display: flex;
    justify-content: space-between;
    align-items: baseline;
  }
  .err {
    color: var(--danger);
  }
  .muted {
    color: var(--text-secondary);
    font-size: 0.85rem;
  }
  .bulk {
    margin: 0.5rem 0;
    border: 1px solid var(--border);
    border-radius: 6px;
    padding: 0.5rem;
  }
  .bulkfields {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
    align-items: end;
  }
  .bulkfields label {
    display: flex;
    flex-direction: column;
    font-size: 0.8rem;
    color: var(--text-secondary);
  }
  .list {
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
    margin-top: 0.5rem;
  }
  .item {
    display: flex;
    gap: 0.5rem;
    align-items: center;
    border-bottom: 1px solid var(--border);
    padding-bottom: 0.3rem;
  }
  .fields {
    display: flex;
    flex-wrap: wrap;
    gap: 0.3rem;
    flex: 1;
  }
  .fields input {
    padding: 0.3rem;
  }
  .fields .title {
    flex: 1;
    min-width: 160px;
  }
  .fields .num {
    width: 4rem;
  }
  .play {
    border: none;
    background: var(--accent);
    color: #fff;
    border-radius: 50%;
    width: 2rem;
    height: 2rem;
    cursor: pointer;
    flex: none;
  }
  .kind {
    align-self: center;
  }
  .actions {
    display: flex;
    gap: 0.5rem;
    margin-top: 0.8rem;
  }
  .link {
    border: none;
    background: none;
    color: var(--accent);
    cursor: pointer;
  }
</style>
