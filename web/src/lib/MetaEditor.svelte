<script lang="ts">
  // Folder metadata editor (opened from the scanner's directory panel).
  // Tables with labeled columns instead of anonymous placeholder inputs; the
  // bulk block explains itself; "save" writes only the rows you changed.
  import { onMount, createEventDispatcher } from 'svelte';
  import { api } from '../api/client';
  import { engine } from '../audio/engine';
  import { push } from 'svelte-spa-router';
  import Modal from './Modal.svelte';
  import Icon from './Icon.svelte';

  export let path: string;

  interface Item {
    id: string;
    kind: 'track' | 'item';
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
  let original = new Map<string, string>(); // id → JSON snapshot for dirty tracking
  let loading = true;
  let error = '';
  let saving = false;
  let savedCount = 0;
  let saveTotal = 0;

  $: audio = items.filter((i) => i.kind === 'track');
  $: videos = items.filter((i) => i.kind !== 'track');

  // bulk fields (empty = don't touch that field)
  let bArtist = '';
  let bAlbum = '';
  let bGenre = '';
  let bYear = '';
  let bDescription = '';

  onMount(async () => {
    try {
      items = (await api.get<{ items: Item[] }>('/admin/scan/items', { path })).items ?? [];
      original = new Map(items.map((i) => [i.id, snap(i)]));
    } catch (e) {
      error = (e as Error).message;
    } finally {
      loading = false;
    }
  });

  function snap(i: Item): string {
    return JSON.stringify([i.title, i.artist, i.album, i.genre, i.year, i.track_no, i.disc_no, i.description]);
  }
  function isDirty(i: Item): boolean {
    return original.get(i.id) !== snap(i);
  }
  $: dirtyCount = items.filter(isDirty).length;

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
    } else {
      await api.put(`/admin/items/${it.id}`, {
        title: it.title,
        year: Number(it.year) || 0,
        description: it.description,
      });
    }
  }

  // Saves ONLY changed rows — a folder of 200 files with 3 edits is 3 requests.
  async function saveAll() {
    const dirty = items.filter(isDirty);
    if (!dirty.length) return;
    saving = true;
    error = '';
    savedCount = 0;
    saveTotal = dirty.length;
    try {
      for (const it of dirty) {
        await saveItem(it);
        original.set(it.id, snap(it));
        savedCount++;
        items = items; // refresh dirty markers
      }
    } catch (e) {
      error = (e as Error).message;
    } finally {
      saving = false;
      items = items;
    }
  }

  function tryClose() {
    if (dirtyCount > 0 && !confirm(`Есть несохранённые изменения (${dirtyCount}). Закрыть без сохранения?`)) return;
    dispatch('close');
  }

  // Preview (audio AND video) opens inline in a nested modal instead of
  // touching the main player/queue — leaving the editor would drop unsaved
  // edits, and auditioning a file must not wipe the user's queue. The main
  // player is paused so the preview isn't drowned by background music.
  let previewItem: Item | null = null;
  let previewURL = '';
  let previewErr = '';
  async function play(it: Item) {
    engine.pause();
    previewItem = it;
    previewURL = '';
    previewErr = '';
    try {
      if (it.kind === 'track') {
        const r = await api.get<{ url: string }>('/audio/play-url/' + it.id);
        previewURL = r.url;
      } else {
        const r = await api.get<{ raw_url: string }>('/video/play-url/item/' + it.id);
        previewURL = r.raw_url;
      }
    } catch (e) {
      previewErr = (e as Error).message;
    }
  }
  function closePreview() {
    previewItem = null;
    previewURL = '';
  }
  function openFull(it: Item) {
    dispatch('close');
    push('/video/items/' + it.id);
  }
  function baseName(p: string): string {
    return p.split('/').pop() ?? p;
  }
</script>

<Modal title={`Редактирование меты — ${path.split('/').pop()}`} width="960px" on:close={tryClose}>
  <p class="muted intro">
    Файлы папки <code>{path}</code>. Изменения пишутся в базу и в теги файлов после «Сохранить».
    Изменённые строки помечаются точкой слева.
  </p>
  {#if error}<p class="err">{error}</p>{/if}

  {#if loading}
    <p class="muted">Загрузка…</p>
  {:else if items.length === 0}
    <p class="muted">В этой папке нет файлов в базе — сначала просканируйте её.</p>
  {:else}
    <details class="bulk">
      <summary>Заполнить всем сразу {#if audio.length}({audio.length} аудио{#if videos.length}, {videos.length} видео{/if}){/if}</summary>
      <p class="muted bulkhint">
        Впишите только то, что должно стать общим (например, один исполнитель и альбом на всю папку) —
        пустые поля не трогаются. Кнопка подставляет значения в строки ниже; затем «Сохранить изменения».
      </p>
      <div class="bulkfields">
        {#if audio.length}
          <label><span>Исполнитель</span><input bind:value={bArtist} placeholder="не менять" /></label>
          <label><span>Альбом</span><input bind:value={bAlbum} placeholder="не менять" /></label>
          <label><span>Жанр</span><input bind:value={bGenre} placeholder="не менять" /></label>
        {/if}
        {#if videos.length}
          <label><span>Описание</span><input bind:value={bDescription} placeholder="не менять" /></label>
        {/if}
        <label><span>Год</span><input bind:value={bYear} placeholder="не менять" type="number" class="nospin" inputmode="numeric" /></label>
        <button on:click={applyBulk}>Подставить</button>
      </div>
    </details>

    {#if audio.length}
      <h4>Аудио <span class="muted">{audio.length}</span></h4>
      <div class="twrap">
        <table>
          <thead>
            <tr><th></th><th>Название</th><th>Исполнитель</th><th>Альбом</th><th>Жанр</th><th>Год</th><th>№</th><th>Диск</th></tr>
          </thead>
          <tbody>
            {#each audio as it (it.id)}
              <tr class:dirty={isDirty(it)}>
                <td class="act">
                  <span class="dot" title="Изменено"></span>
                  <button class="icon" title={`Прослушать: ${baseName(it.path)}`} on:click={() => play(it)}>
                    <Icon name="play" size={13} />
                  </button>
                </td>
                <td class="grow"><input bind:value={it.title} title={baseName(it.path)} /></td>
                <td><input bind:value={it.artist} /></td>
                <td><input bind:value={it.album} /></td>
                <td class="mid"><input bind:value={it.genre} /></td>
                <td class="num"><input type="number" class="nospin" inputmode="numeric" bind:value={it.year} /></td>
                <td class="numxs"><input type="number" bind:value={it.track_no} /></td>
                <td class="numxs"><input type="number" bind:value={it.disc_no} /></td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {/if}

    {#if videos.length}
      <h4>Видео <span class="muted">{videos.length}</span></h4>
      <div class="twrap">
        <table>
          <thead>
            <tr><th></th><th>Название</th><th>Год</th><th>Описание</th></tr>
          </thead>
          <tbody>
            {#each videos as it (it.id)}
              <tr class:dirty={isDirty(it)}>
                <td class="act">
                  <span class="dot" title="Изменено"></span>
                  <button class="icon" title={`Открыть: ${baseName(it.path)}`} on:click={() => play(it)}>
                    <Icon name="play" size={13} />
                  </button>
                </td>
                <td><input bind:value={it.title} title={baseName(it.path)} /></td>
                <td class="num"><input type="number" class="nospin" inputmode="numeric" bind:value={it.year} /></td>
                <td class="grow"><input bind:value={it.description} /></td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {/if}
  {/if}

  <svelte:fragment slot="actions">
    {#if saving}
      <span class="muted">Сохранение… {savedCount} / {saveTotal}</span>
    {:else if dirtyCount > 0}
      <span class="muted">Изменено строк: {dirtyCount}</span>
    {/if}
    <button on:click={tryClose}>Закрыть</button>
    <button class="primary" on:click={saveAll} disabled={saving || dirtyCount === 0}>
      {saving ? 'Сохранение…' : 'Сохранить изменения'}
    </button>
  </svelte:fragment>
</Modal>

{#if previewItem}
  <Modal title={`Предпросмотр — ${previewItem.title || baseName(previewItem.path)}`} width="820px" on:close={closePreview}>
    {#if previewErr}
      <p class="err">{previewErr}</p>
    {:else if previewURL}
      {#if previewItem.kind === 'track'}
        <audio class="apreview" src={previewURL} controls autoplay></audio>
      {:else}
        <!-- svelte-ignore a11y-media-has-caption -->
        <video class="preview" src={previewURL} controls autoplay></video>
      {/if}
    {:else}
      <p class="muted">Загрузка…</p>
    {/if}
    <svelte:fragment slot="actions">
      {#if previewItem.kind !== 'track'}
        <button on:click={() => previewItem && openFull(previewItem)}>Открыть в плеере</button>
      {/if}
      <button class="primary" on:click={closePreview}>Закрыть</button>
    </svelte:fragment>
  </Modal>
{/if}

<style>
  .preview {
    width: 100%;
    max-height: 60vh;
    background: #000;
    border-radius: var(--radius-sm);
  }
  .intro {
    margin: 0;
    font-size: var(--fs-sm);
  }
  .intro code {
    font-size: var(--fs-xs);
    word-break: break-all;
  }
  .bulk {
    border: 1px solid var(--border);
    border-radius: var(--radius-sm);
    padding: var(--space-2) var(--space-3);
    background: var(--bg-secondary);
  }
  .bulk summary {
    cursor: pointer;
    font-weight: var(--weight-semibold);
    font-size: var(--fs-sm);
  }
  .bulkhint {
    font-size: var(--fs-xs);
    margin: var(--space-2) 0;
    max-width: 640px;
  }
  .bulkfields {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
    align-items: end;
  }
  .bulkfields label {
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
    font-size: var(--fs-xs);
    color: var(--text-secondary);
  }
  .bulkfields input {
    min-width: 9rem;
  }
  .bulkfields input[type='number'] {
    min-width: 5rem;
    width: 5rem;
  }
  h4 {
    margin: var(--space-2) 0 var(--space-1);
    font-size: var(--fs-sm);
    font-weight: var(--weight-semibold);
  }
  .twrap {
    overflow-x: auto;
  }
  table {
    width: 100%;
    border-collapse: collapse;
  }
  th,
  td {
    padding: 0.25rem 0.3rem;
    text-align: left;
    border-bottom: 1px solid var(--border);
    vertical-align: middle;
  }
  thead th {
    color: var(--text-secondary);
    font-size: var(--fs-xs);
    font-weight: var(--weight-semibold);
    text-transform: uppercase;
    letter-spacing: 0.04em;
    white-space: nowrap;
  }
  td input {
    width: 100%;
    min-width: 6rem;
    padding: 0.3rem 0.4rem;
  }
  td.num input {
    min-width: 4.5rem;
    width: 4.5rem;
  }
  td.numxs input {
    min-width: 3.2rem;
    width: 3.2rem;
  }
  td.mid input {
    min-width: 5rem;
  }
  td.grow {
    width: 26%;
  }
  .act {
    white-space: nowrap;
    width: 3.4rem;
  }
  .dot {
    display: inline-block;
    width: 7px;
    height: 7px;
    border-radius: var(--radius-pill);
    background: transparent;
    margin-right: 0.25rem;
    vertical-align: middle;
  }
  tr.dirty .dot {
    background: var(--accent);
  }
  tr.dirty {
    background: color-mix(in srgb, var(--accent) 6%, transparent);
  }
  .icon {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    padding: 0.25rem;
    min-width: 26px;
    min-height: 26px;
    border-radius: var(--radius-pill);
    background: none;
  }
  .apreview {
    width: 100%;
  }
</style>
