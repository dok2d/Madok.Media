<script lang="ts">
  import { onPasteImage } from '../lib/pasteImage';
  import ImagePickModal from '../lib/ImagePickModal.svelte';
  import { coverFallback } from '../lib/coverFallback';
  import { push } from 'svelte-spa-router';
  import { api } from '../api/client';
  import type { Series } from '../api/types';
  import EditModal from '../lib/EditModal.svelte';
  import Icon from '../lib/Icon.svelte';
  import { confirmModal } from '../lib/modal';
  import { user } from '../stores/auth';

  export let params: { id?: string } = {};
  let series: Series | null = null;
  let seasons: { number: number }[] = [];
  let episodes: Record<number, { id: string; number: number; title: string; watched: boolean }[]> = {};
  let openSeason = -1;
  let error = '';
  $: isAdmin = $user?.role === 'admin';
  let editing = false;
  let showPick = false;
  let coverBust = 0; // cache-bust the cover <img> after upload
  let hasCover = false;

  async function uploadCoverFile(file: File) {
    if (!series) return;
    const fd = new FormData();
    fd.append('cover', file);
    try {
      const res = await fetch(`/api/v1/admin/series/${series.id}/cover`, {
        method: 'POST',
        credentials: 'include',
        body: fd,
      });
      if (!res.ok) throw new Error('upload failed');
      hasCover = true;
      coverBust++;
    } catch {
      error = 'Не удалось загрузить обложку';
    }
  }

  // Load on param change; reset per-series season/episode state so a reused
  // component never shows the previous series' episodes.
  let loadedId = '';
  $: if (params.id && params.id !== loadedId) {
    loadedId = params.id;
    void load(params.id);
  }
  async function load(id: string) {
    error = '';
    episodes = {};
    openSeason = -1;
    try {
      const res = await api.get<{ series: Series; seasons: { number: number }[] }>('/series/' + id);
      if (id !== loadedId) return;
      series = res.series;
      seasons = res.seasons ?? [];
      hasCover = !!res.series.poster_path;
    } catch (e) {
      error = (e as Error).message;
    }
  }

  async function save(e: CustomEvent<Record<string, string | number>>) {
    if (!series) return;
    const v = e.detail;
    await api.put(`/admin/series/${series.id}`, {
      title: String(v.title ?? ''),
      description: String(v.description ?? ''),
    });
    series = { ...series, title: String(v.title ?? series.title), description: String(v.description ?? '') };
    editing = false;
  }
  async function remove() {
    if (!series) return;
    if (
      !(await confirmModal(`Удалить сериал «${series.title}» и все его эпизоды из базы? Файлы на диске останутся.`, {
        ok: 'Удалить',
        danger: true,
      }))
    )
      return;
    await api.del(`/admin/series/${series.id}`);
    push('/video/series');
  }

  async function toggleSeason(n: number) {
    openSeason = openSeason === n ? -1 : n;
    if (openSeason === n && !episodes[n]) {
      const res = await api.get<{ episodes: (typeof episodes)[number] }>(`/series/${params.id}/seasons/${n}`);
      episodes[n] = res.episodes ?? [];
      episodes = episodes;
    }
  }

  import { onMount as __om } from 'svelte';
  __om(() =>
    onPasteImage((f) => void uploadCoverFile(f), {
      confirm: 'Установить изображение из буфера обложкой сериала?',
      when: () => isAdmin,
    }),
  );
</script>

{#if error}<p class="err">{error}</p>{/if}
{#if series}
  <div class="titlebar">
    {#if hasCover}
      <img class="poster" src={`/api/v1/covers/${series.id}?size=512&v=${coverBust}`} alt="" use:coverFallback={'film'} />
    {/if}
    <div class="meta">
      <h1>{series.title}</h1>
      {#if series.description}<p class="muted">{series.description}</p>{/if}
      {#if isAdmin}
        <div class="adminbtns">
          <button on:click={() => (editing = true)}>Редактировать</button>
          <button on:click={() => (showPick = true)}>Обложка…</button>
          <button class="danger" on:click={remove}>Удалить</button>
        </div>
      {/if}
    </div>
  </div>
  <h2>Сезоны</h2>
  {#each seasons as s (s.number)}
    <div class="season">
      <button class="season-head" on:click={() => toggleSeason(s.number)}>
        <Icon name={openSeason === s.number ? 'chevron-down' : 'chevron-right'} size={14} /> Сезон {s.number}
      </button>
      {#if openSeason === s.number && episodes[s.number]}
        <ul>
          {#each episodes[s.number] as e (e.id)}
            <li>
              <a href={'#/video/episodes/' + e.id}>{e.number}. {e.title}</a>
              {#if e.watched}<span class="badge">просмотрено</span>{/if}
            </li>
          {/each}
        </ul>
      {/if}
    </div>
  {/each}
{/if}

{#if editing && series}
  <EditModal
    title="Редактирование сериала"
    fields={[
      { key: 'title', label: 'Название', value: series.title ?? '' },
      { key: 'description', label: 'Описание', value: series.description ?? '' , type: 'textarea' },
    ]}
    on:save={save}
    on:close={() => (editing = false)}
  />
{/if}

{#if showPick}
  <ImagePickModal
    title="Обложка сериала"
    on:close={() => (showPick = false)}
    on:pick={(e) => {
      showPick = false;
      void uploadCoverFile(e.detail);
    }}
  />
{/if}

<style>
  .err {
    color: var(--danger);
  }
  /* Hero-шапка в стиле страницы исполнителя. */
  .titlebar {
    display: flex;
    align-items: center;
    gap: var(--space-5);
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
  @media (max-width: 600px) {
    .titlebar {
      flex-direction: column;
      align-items: flex-start;
      gap: var(--space-3);
    }
  }
  .titlebar h1 {
    margin: 0 0 var(--space-1);
  }
  .titlebar .meta {
    flex: 1;
    min-width: 0;
  }
  .poster {
    width: 140px;
    height: 200px;
    border-radius: var(--radius-md);
    object-fit: cover;
    flex: 0 0 auto;
    box-shadow: var(--shadow-2);
  }
  .titlebar .muted {
    margin: 0 0 var(--space-3);
    font-size: var(--fs-sm);
    max-width: 64ch;
    display: -webkit-box;
    -webkit-line-clamp: 3;
    line-clamp: 3;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  .adminbtns {
    display: flex;
    gap: 0.5rem;
    flex-wrap: wrap;
    margin-top: 0.5rem;
  }
  .danger {
    color: var(--danger);
  }
  .muted {
    color: var(--text-secondary);
  }
  .season-head {
    background: none;
    border: none;
    color: var(--text-primary);
    font-size: 1rem;
    cursor: pointer;
    padding: 0.4rem 0;
  }
  ul {
    list-style: none;
    padding: 0 0 0 1.5rem;
  }
  li {
    padding: 0.25rem 0;
    display: flex;
    gap: 0.5rem;
    align-items: center;
  }
  .badge {
    font-size: 0.7rem;
    background: var(--accent);
    color: var(--accent-text);
    padding: 0.1rem 0.4rem;
    border-radius: 999px;
  }
</style>
