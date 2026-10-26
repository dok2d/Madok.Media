<script lang="ts">
  import { onPasteImage } from '../lib/pasteImage';
  import ImagePickModal from '../lib/ImagePickModal.svelte';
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
  // Диапазон годов участников — строкой статистики в hero.
  $: yearsRange = (() => {
    const ys = items.map((m) => m.year).filter((y): y is number => !!y);
    if (!ys.length) return '';
    const lo = Math.min(...ys);
    const hi = Math.max(...ys);
    return lo === hi ? String(lo) : `${lo}–${hi}`;
  })();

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
  let showPick = false;
  let posterBusy = false;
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
<div class="hero">
  <div class="heroinner">
    {#if hasPoster}
      <img class="art" src={`/api/v1/covers/${loadedId}?size=512${posterVer ? '&v=' + posterVer : ''}`} alt="" use:coverFallback={'film'} />
    {:else}
      <span class="art letterart">{(title || '?').charAt(0).toUpperCase()}</span>
    {/if}
    <div class="meta">
      <h1>{title}</h1>
      <p class="stats muted">
        фильмов: {items.length}{#if yearsRange} · {yearsRange}{/if}
      </p>
      {#if isAdmin}
        <div class="heroactions adminbtns">
          <button on:click={() => (showPick = true)} disabled={posterBusy}>
            {posterBusy ? 'Загрузка…' : hasPoster ? 'Сменить постер' : 'Загрузить постер'}
          </button>
          {#if sectionId}
            <a class="btnlike" href={addHref}>Добавить фильмы…</a>
          {/if}
          <button class="danger" on:click={dissolve}>Расформировать</button>
        </div>
      {/if}
    </div>
  </div>
</div>
{#if error}<p class="err">{error}</p>{/if}

{#if loading}
  <p class="muted">Загрузка…</p>
{:else}
  <div class="grid">
    {#each items as m (m.id)}
      <div class="cell">
        <a class="card" href={'#/video/items/' + m.id}>
          <span class="art">
            <img src={`/api/v1/covers/${m.id}?size=512&variant=wide`} alt="" loading="lazy" use:coverFallback={'film'} />
            {#if m.year}<span class="ybadge">{m.year}</span>{/if}
          </span>
          <span class="cap">{m.title}</span>
        </a>
        {#if isAdmin}
          <button class="unlink" title="Убрать из франшизы" on:click={() => removeOne(m)}>
            <Icon name="x" size={13} />
          </button>
        {/if}
      </div>
    {/each}
  </div>
{/if}

{#if showPick}
  <ImagePickModal
    title="Постер франшизы"
    on:close={() => (showPick = false)}
    on:pick={(e) => {
      showPick = false;
      void uploadPosterFile(e.detail);
    }}
  />
{/if}

<style>
  .danger {
    color: var(--danger);
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(var(--tile-wide), 1fr));
    gap: var(--space-4);
  }
  .cell {
    position: relative;
  }
  /* Card look mirrors MediaGrid: 16:9 art, year pill bottom-left. */
  .card {
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
    color: inherit;
    text-decoration: none;
  }
  .art {
    position: relative;
    aspect-ratio: 16 / 9;
    border-radius: var(--radius-md);
    overflow: hidden;
    background: var(--bg-secondary);
    display: block;
  }
  .art img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .ybadge {
    position: absolute;
    left: 0.4rem;
    bottom: 0.4rem;
    padding: 0.1rem 0.45rem;
    border-radius: var(--radius-pill);
    background: rgba(0, 0, 0, 0.55);
    color: #fff;
    font-size: var(--fs-xs);
    font-variant-numeric: tabular-nums;
    backdrop-filter: blur(2px);
  }
  .cap {
    font-size: 0.9rem;
    line-height: 1.25;
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  .card:hover .cap {
    color: var(--accent);
  }
  /* Admin: remove-from-franchise as an overlay chip on the art. */
  .unlink {
    position: absolute;
    top: 0.4rem;
    right: 0.4rem;
    width: 26px;
    height: 26px;
    border: none;
    border-radius: var(--radius-pill);
    background: rgba(0, 0, 0, 0.55);
    color: #fff;
    display: grid;
    place-items: center;
    cursor: pointer;
  }
  .unlink:hover {
    background: var(--danger);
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

  /* Hero-шапка в стиле страницы исполнителя. */
  .hero {
    background: linear-gradient(
      145deg,
      color-mix(in srgb, var(--accent) 22%, var(--bg-elevated)),
      var(--bg-elevated) 65%
    );
    border-radius: var(--radius-lg, 12px);
    padding: var(--space-4) var(--space-5);
    box-shadow: var(--shadow-1);
    margin-bottom: var(--space-5);
  }
  .heroinner {
    display: flex;
    align-items: center;
    gap: var(--space-5);
  }
  @media (max-width: 600px) {
    .heroinner {
      flex-direction: column;
      align-items: flex-start;
      gap: var(--space-3);
    }
  }
  .hero .meta {
    flex: 1;
    min-width: 0;
  }
  .hero h1 {
    margin: 0 0 var(--space-1);
  }
  .stats {
    margin: 0 0 var(--space-2);
    font-size: var(--fs-sm);
  }
  .heroactions {
    display: flex;
    gap: var(--space-2);
    flex-wrap: wrap;
  }
  .hero .art {
    width: 140px;
    height: 140px;
    border-radius: var(--radius-md);
    object-fit: cover;
    flex: 0 0 auto;
    box-shadow: var(--shadow-2);
  }
  .letterart {
    display: grid;
    place-items: center;
    background: var(--bg-secondary);
    color: var(--text-secondary);
    font-size: 3rem;
    font-weight: var(--weight-bold);
  }
</style>
