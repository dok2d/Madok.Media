<script lang="ts">
  // One franchise: its video items oldest-release-first. Members are unified
  // video_item rows, so cards link to the item page and posters come by id.
  import { api } from '../api/client';
  import Crumbs from '../lib/Crumbs.svelte';
  import Icon from '../lib/Icon.svelte';
  import { coverFallback } from '../lib/coverFallback';
  import { user } from '../stores/auth';
  import { confirmModal } from '../lib/modal';
  import { push } from 'svelte-spa-router';

  export let params: { id?: string } = {};

  interface Item {
    id: string;
    title: string;
    year?: number;
  }
  let title = '';
  let items: Item[] = [];
  let error = '';
  let loading = true;
  $: isAdmin = $user?.role === 'admin';

  let loadedId = '';
  $: if (params.id && params.id !== loadedId) {
    loadedId = params.id;
    void load(params.id);
  }
  async function load(id: string) {
    loading = true;
    try {
      const r = await api.get<{ title: string; data: Item[] }>('/video/franchises/' + id);
      if (id !== loadedId) return;
      title = r.title;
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
  async function dissolve() {
    if (!(await confirmModal(`Расформировать франшизу «${title}»? Все фильмы вернутся в общий список раздела.`, { ok: 'Расформировать', danger: true }))) return;
    await api.del('/admin/franchises/' + loadedId);
    history.back();
  }
</script>

<Crumbs items={[{ title: 'Видео', href: '#/video' }]} current={title || 'Франшиза'} />
<div class="head">
  <h1>{title} {#if items.length}<span class="count">{items.length}</span>{/if}</h1>
  {#if isAdmin}
    <button class="danger" on:click={dissolve}>Расформировать</button>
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
    grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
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
</style>
