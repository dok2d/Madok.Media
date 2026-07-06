<script lang="ts">
  import { onPasteImage } from '../lib/pasteImage';
  // One franchise: its video items oldest-release-first. Members are unified
  // video_item rows, so cards link to the item page and posters come by id.
  import { api } from '../api/client';
  import Crumbs from '../lib/Crumbs.svelte';
  import Icon from '../lib/Icon.svelte';
  import { coverFallback } from '../lib/coverFallback';
  import { user } from '../stores/auth';
  import { confirmModal } from '../lib/modal';

  export let params: { id?: string } = {};

  interface Item {
    id: string;
    title: string;
    year?: number;
  }
  let title = '';
  let sectionId = '';
  let hasPoster = false;
  let posterVer = 0; // cache-bust after upload
  let items: Item[] = [];
  let error = '';
  let loading = true;
  $: isAdmin = $user?.role === 'admin';
  $: addHref = '#/video/sections/' + sectionId + '?group=' + encodeURIComponent(title);

  let loadedId = '';
  $: if (params.id && params.id !== loadedId) {
    loadedId = params.id;
    void load(params.id);
  }
  async function load(id: string) {
    loading = true;
    try {
      const r = await api.get<{ title: string; has_poster: boolean; data: Item[]; section_id?: string }>(
        '/video/franchises/' + id,
      );
      if (id !== loadedId) return;
      title = r.title;
      hasPoster = r.has_poster;
      sectionId = r.section_id ?? '';
      items = r.data ?? [];
    } catch (e) {
      error = (e as Error).message;
    } finally {
      loading = false;
    }
  }

  async function removeOne(m: Item) {
    if (!(await confirmModal(`Убрать «${m.title}» из франшизы? Фильм вернётся в общий список раздела.`, { ok: 'Убрать' }))) return;
    await api.post('/admin/franchises/unassign', { item_ids: [m.id] });
    items = items.filter((x) => x.id !== m.id);
    if (!items.length) history.back();
  }
  let posterInput: HTMLInputElement;
  let posterBusy = false;
  async function uploadPoster(e: Event) {
    const file = (e.target as HTMLInputElement).files?.[0];
    if (file) await uploadPosterFile(file);
    if (posterInput) posterInput.value = '';
  }
  async function uploadPosterFile(file: File) {
    if (!loadedId) return;
    posterBusy = true;
    try {
      const fd = new FormData();
      fd.append('cover', file);
      const res = await fetch(`/api/v1/admin/franchises/${loadedId}/poster`, {
        method: 'POST',
        credentials: 'include',
        body: fd,
      });
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      hasPoster = true;
      posterVer = Date.now();
    } finally {
      posterBusy = false;
      if (posterInput) posterInput.value = '';
    }
  }

  async function dissolve() {
    if (!(await confirmModal(`Расформировать франшизу «${title}»? Все фильмы вернутся в общий список раздела.`, { ok: 'Расформировать', danger: true }))) return;
    await api.del('/admin/franchises/' + loadedId);
    history.back();
  }

  import { onMount as __om } from 'svelte';
  __om(() =>
    onPasteImage((f) => void uploadPosterFile(f), {
      confirm: 'Установить изображение из буфера постером франшизы?',
      when: () => isAdmin,
    }),
  );
</script>

<Crumbs items={[{ title: 'Видео', href: '#/video' }]} current={title || 'Франшиза'} />
<div class="head">
  <div class="titlewrap">
    {#if hasPoster}
      <img class="poster" src={`/api/v1/covers/${loadedId}?size=128${posterVer ? '&v=' + posterVer : ''}`} alt="" use:coverFallback={'film'} />
    {/if}
    <h1>{title} {#if items.length}<span class="count">{items.length}</span>{/if}</h1>
  </div>
  {#if isAdmin}
    <div class="adminbtns">
      <input type="file" accept="image/*,.webp" bind:this={posterInput} on:change={uploadPoster} style="display:none" />
      <button on:click={() => posterInput.click()} disabled={posterBusy}>
        {posterBusy ? 'Загрузка…' : hasPoster ? 'Сменить постер' : 'Загрузить постер'}
      </button>
      {#if sectionId}
        <a class="btnlike" href={addHref}>Добавить фильмы…</a>
      {/if}
      <button class="danger" on:click={dissolve}>Расформировать</button>
    </div>
  {/if}
</div>
{#if error}<p class="err">{error}</p>{/if}

{#if loading}
  <p class="muted">Загрузка…</p>
{:else}
  <div class="grid">
    {#each items as m (m.id)}
      <div class="cell">
        <a class="card" href={'#/video/items/' + m.id}>
          <span class="thumb">
            <img src={`/api/v1/covers/${m.id}?size=512`} alt="" loading="lazy" use:coverFallback={'film'} />
          </span>
          <span class="title">{m.title}{#if m.year} <span class="muted">({m.year})</span>{/if}</span>
        </a>
        {#if isAdmin}
          <button class="unlink" title="Убрать из франшизы" on:click={() => removeOne(m)}>убрать</button>
        {/if}
      </div>
    {/each}
  </div>
{/if}

<style>
  .head {
    display: flex;
    justify-content: space-between;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--space-2);
  }
  .count {
    font-size: var(--fs-sm);
    font-weight: 400;
    color: var(--text-secondary);
    margin-left: 0.35rem;
  }
  .danger {
    color: var(--danger);
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(var(--tile-wide), 1fr));
    gap: var(--space-4);
  }
  .card {
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
    color: inherit;
    text-decoration: none;
  }
  .thumb {
    aspect-ratio: 16 / 9;
    border-radius: 6px;
    overflow: hidden;
    background: var(--bg-secondary);
    display: block;
  }
  .thumb img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .title {
    font-size: var(--fs-sm);
    font-weight: var(--weight-semibold);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .card:hover .title {
    color: var(--accent);
  }
  .unlink {
    background: none;
    border: none;
    padding: 0;
    font-size: var(--fs-xs);
    color: var(--text-secondary);
  }
  .unlink:hover {
    color: var(--danger);
  }
  .titlewrap {
    display: flex;
    align-items: center;
    gap: var(--space-3);
    min-width: 0;
  }
  .titlewrap h1 {
    margin: 0;
  }
  .poster {
    width: 56px;
    height: 56px;
    border-radius: var(--radius-sm);
    object-fit: cover;
    flex: 0 0 auto;
    box-shadow: var(--shadow-1);
  }
  .adminbtns {
    display: flex;
    gap: var(--space-2);
    align-items: center;
    flex-wrap: wrap;
  }
  .btnlike {
    display: inline-block;
    padding: 0.4rem 0.8rem;
    border: 1px solid var(--border);
    border-radius: var(--radius-sm);
    background: var(--bg-elevated);
    color: var(--text-primary);
    text-decoration: none;
    font-size: var(--fs-sm);
  }
  .btnlike:hover {
    border-color: var(--accent);
    color: var(--accent);
  }
</style>
