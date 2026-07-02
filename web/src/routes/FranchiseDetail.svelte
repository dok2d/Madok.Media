<script lang="ts">
  import { api } from '../api/client';
  import type { Movie } from '../api/types';
  import VideoCard from '../lib/VideoCard.svelte';
  import Crumbs from '../lib/Crumbs.svelte';
  import { user } from '../stores/auth';
  import { confirmModal } from '../lib/modal';
  import { push } from 'svelte-spa-router';

  export let params: { id?: string } = {};

  let title = '';
  let movies: Movie[] = [];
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
      const r = await api.get<{ title: string; data: Movie[] }>('/video/franchises/' + id);
      if (id !== loadedId) return;
      title = r.title;
      movies = r.data ?? [];
    } catch (e) {
      error = (e as Error).message;
    } finally {
      loading = false;
    }
  }

  async function removeOne(m: Movie) {
    if (!(await confirmModal(`Убрать «${m.title}» из франшизы? Фильм вернётся в общий список.`, { ok: 'Убрать' }))) return;
    await api.post('/admin/franchises/unassign', { movie_ids: [m.id] });
    movies = movies.filter((x) => x.id !== m.id);
    if (!movies.length) push('/video/movies');
  }
  async function dissolve() {
    if (!(await confirmModal(`Расформировать франшизу «${title}»? Все фильмы вернутся в общий список.`, { ok: 'Расформировать', danger: true }))) return;
    await api.del('/admin/franchises/' + loadedId);
    push('/video/movies');
  }
</script>

<Crumbs items={[{ title: 'Фильмы', href: '#/video/movies' }]} current={title || 'Франшиза'} />
<div class="head">
  <h1>{title} {#if movies.length}<span class="count">{movies.length}</span>{/if}</h1>
  {#if isAdmin}
    <button class="danger" on:click={dissolve}>Расформировать</button>
  {/if}
</div>
{#if error}<p class="err">{error}</p>{/if}

{#if loading}
  <p class="muted">Загрузка…</p>
{:else}
  <div class="grid">
    {#each movies as m (m.id)}
      <div class="cell">
        <VideoCard id={m.id} title={m.title} year={m.year} />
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
  .cell {
    position: relative;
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
