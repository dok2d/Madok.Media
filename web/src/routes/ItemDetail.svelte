<script lang="ts">
  import { api } from '../api/client';
  import { getAudioLangPriority } from '../lib/userSettings';
  import { push } from 'svelte-spa-router';
  import type { UserSettings, VideoContainer, VideoItem } from '../api/types';
  import VideoPlayer from '../video/VideoPlayer.svelte';
  import VideoCoverModal from '../lib/VideoCoverModal.svelte';
  import EditModal from '../lib/EditModal.svelte';
  import Crumbs from '../lib/Crumbs.svelte';
  import Icon from '../lib/Icon.svelte';
  import { coverFallback } from '../lib/coverFallback';
  import FileInfoModal from '../lib/FileInfoModal.svelte';
  import { confirmModal } from '../lib/modal';
  import { user } from '../stores/auth';

  export let params: { id?: string } = {};

  let item: VideoItem | null = null;
  let crumbs: VideoContainer[] = [];
  let audioTracks: { index: number; language: string; is_default?: boolean }[] = [];
  let langPriority: string[] = ['en'];
  let nextHref = '';
  let prevHref = '';
  let error = '';
  $: isAdmin = $user?.role === 'admin';
  let editing = false;
  let altTitles = ''; // альтернативные названия (поиск; публично не видны)
  let coverPick = false;
  let coverBust = 0; // cache-bust обложки в hero после смены
  // Шапка сжимает окно плеера, поэтому сворачивается; на мобильном —
  // свёрнута изначально. Выбор запоминается.
  const heroStored = localStorage.getItem('videoHeroOpen');
  let heroOpen =
    heroStored != null ? heroStored === '1' : !window.matchMedia('(max-width: 700px)').matches;
  function toggleHero() {
    heroOpen = !heroOpen;
    localStorage.setItem('videoHeroOpen', heroOpen ? '1' : '0');
    // Контейнер страницы фиксирован по высоте — ResizeObserver плеера не
    // видит сжатие шапки. Пинаем пересчёт явно (после перерисовки DOM).
    requestAnimationFrame(() => window.dispatchEvent(new Event('resize')));
  }
  function fmtLen(sec: number): string {
    const h = Math.floor(sec / 3600);
    const m = Math.round((sec % 3600) / 60);
    return h > 0 ? `${h} ч ${m} мин` : `${m} мин`;
  }
  let info: { title: string; fields: { name: string; value: string }[] } | null = null;
  async function showInfo() {
    if (!params.id) return;
    try {
      info = await api.get(`/admin/items/${params.id}/info`);
    } catch (e) {
      info = { title: item?.title ?? '', fields: [{ name: 'error', value: (e as Error).message }] };
    }
  }

  let loadedId = '';
  $: if (params.id && params.id !== loadedId) {
    loadedId = params.id;
    void load(params.id);
  }

  async function load(id: string) {
    error = '';
    try {
      const res = await api.get<{
        item: VideoItem;
        audio_tracks: typeof audioTracks;
        next_id?: string;
        prev_id?: string;
        breadcrumb?: VideoContainer[];
        alt_titles?: string; // только для админа — служебное поле поиска
      }>('/items/' + id);
      item = res.item;
      altTitles = res.alt_titles ?? '';
      crumbs = res.breadcrumb ?? [];
      audioTracks = res.audio_tracks ?? [];
      nextHref = res.next_id ? '/video/items/' + res.next_id : '';
      prevHref = res.prev_id ? '/video/items/' + res.prev_id : '';
      langPriority = await getAudioLangPriority(); // cached (5 min TTL)
    } catch (e) {
      error = (e as Error).message;
    }
  }

  async function save(e: CustomEvent<Record<string, string | number>>) {
    if (!item) return;
    const v = e.detail;
    await api.put(`/admin/items/${item.id}`, {
      title: String(v.title ?? ''),
      year: Number(v.year) || 0,
      description: String(v.description ?? ''),
      alt_titles: String(v.alt_titles ?? ''),
    });
    item = { ...item, title: String(v.title ?? item.title), description: String(v.description ?? '') };
    altTitles = String(v.alt_titles ?? '');
    editing = false;
  }
  async function remove() {
    if (!item) return;
    if (!(await confirmModal(`Удалить «${item.title}» из базы?`, { ok: 'Удалить', danger: true }))) return;
    await api.del(`/admin/items/${item.id}`);
    if (crumbs.length) push('/video/containers/' + crumbs[crumbs.length - 1].id);
    else history.back();
  }
</script>

{#if error}<p class="err">{error}</p>{/if}
{#if item && params.id}
  <div class="hero" class:closed={!heroOpen}>
    <div class="topline">
      <Crumbs
        items={crumbs.map((c) => ({ title: c.title, href: '#/video/containers/' + c.id }))}
        current={heroOpen ? '' : item.title}
      />
      <button class="toggle" title={heroOpen ? 'Свернуть шапку' : 'Развернуть шапку'} on:click={toggleHero}>
        <Icon name={heroOpen ? 'chevron-up' : 'chevron-down'} size={16} />
      </button>
    </div>
    {#if heroOpen}
      <div class="heroinner">
        <img class="art wide" src={`/api/v1/covers/${params.id}?size=512&variant=wide${coverBust ? '&v=' + coverBust : ''}`} alt="" use:coverFallback={'film'} />
        <div class="meta">
          <h1>{item.title}{#if item.year}&nbsp;<span class="year">({item.year})</span>{/if}</h1>
          {#if item.duration_seconds}
            <p class="stats muted">{fmtLen(item.duration_seconds)}</p>
          {/if}
          {#if item.description}<p class="bio muted">{item.description}</p>{/if}
          {#if isAdmin}
            <div class="heroactions">
              <button on:click={showInfo}>О файле</button>
              <button on:click={() => (editing = true)}>Редактировать</button>
              <button on:click={() => (coverPick = true)}>Обложка…</button>
              <button class="danger" on:click={remove}>Удалить</button>
            </div>
          {/if}
        </div>
      </div>
    {/if}
  </div>

  {#if info}
    <FileInfoModal title={info.title} fields={info.fields} on:close={() => (info = null)} />
  {/if}

  {#if coverPick}
    <VideoCoverModal
      itemId={params.id}
      on:close={() => (coverPick = false)}
      on:done={() => {
        coverPick = false;
        coverBust = Date.now();
      }}
    />
  {/if}

  <VideoPlayer
    mediaType="item"
    mediaId={params.id}
    title={item.title}
    {audioTracks}
    {langPriority}
    {nextHref}
    {prevHref}
    totalDuration={item.duration_seconds ?? 0}
  />
{/if}

{#if editing && item}
  <EditModal
    title="Редактирование"
    fields={[
      { key: 'title', label: 'Название', value: item.title ?? '' },
      { key: 'year', label: 'Год', value: item.year ?? 0, type: 'year' },
      { key: 'description', label: 'Описание', value: item.description ?? '', type: 'textarea' },
      {
        key: 'alt_titles',
        label: 'Альтернативные названия (для поиска, не отображаются)',
        value: altTitles,
        type: 'textarea',
      },
    ]}
    on:save={save}
    on:close={() => (editing = false)}
  />
{/if}

<style>
  .err {
    color: var(--danger);
  }
  .danger {
    color: var(--danger);
  }
  .muted {
    color: var(--text-secondary);
    margin-top: 1rem;
  }

  /* Hero-шапка в стиле страницы исполнителя — компактная, чтобы не
     отъедать высоту у плеера; сворачивается до строки с крошками. */
  .hero {
    background: linear-gradient(
      145deg,
      color-mix(in srgb, var(--accent) 22%, var(--bg-elevated)),
      var(--bg-elevated) 65%
    );
    border-radius: var(--radius-lg, 12px);
    padding: var(--space-2) var(--space-4) var(--space-3);
    box-shadow: var(--shadow-1);
    margin-bottom: var(--space-3);
  }
  .hero.closed {
    padding-bottom: var(--space-2);
  }
  .topline {
    display: flex;
    align-items: center;
    gap: var(--space-2);
  }
  .topline :global(nav.crumbs) {
    flex: 1;
    min-width: 0;
    /* у Crumbs свой нижний отступ — внутри строки он сбивает центровку;
       nav.crumbs — иначе проигрываем по специфичности scoped-стилю */
    margin-bottom: 0;
  }
  .toggle {
    flex: 0 0 auto;
    border: none;
    background: none;
    color: var(--text-secondary);
    padding: 0.2rem 0.3rem;
  }
  .toggle:hover {
    color: var(--accent);
  }
  .heroinner {
    display: flex;
    align-items: center;
    gap: var(--space-4);
    margin-top: var(--space-2);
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
    font-size: var(--fs-lg);
  }
  .hero .year {
    font-weight: 400;
    color: var(--text-secondary);
  }
  .stats {
    margin: 0 0 var(--space-2);
    font-size: var(--fs-sm);
  }
  .bio {
    margin: 0 0 var(--space-2);
    font-size: var(--fs-sm);
    max-width: 64ch;
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  .heroactions {
    display: flex;
    gap: var(--space-2);
    flex-wrap: wrap;
  }
  .art {
    width: 150px;
    aspect-ratio: 16 / 9;
    border-radius: var(--radius-md);
    object-fit: cover;
    flex: 0 0 auto;
    box-shadow: var(--shadow-2);
  }
</style>
