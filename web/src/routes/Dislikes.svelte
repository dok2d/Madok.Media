<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { ListResponse, Track } from '../api/types';
  import Pager from '../lib/Pager.svelte';

  const LIMIT = 100;
  let tracks: Track[] = [];
  let page = 0;
  let total = 0;
  let error = '';
  let loading = true;

  async function load() {
    loading = true;
    try {
      const res = await api.get<ListResponse<Track>>('/dislikes/tracks', {
        limit: LIMIT,
        offset: page * LIMIT,
      });
      tracks = res.data ?? [];
      total = res.total ?? 0;
    } catch (e) {
      error = (e as Error).message;
    } finally {
      loading = false;
    }
  }
  function onPage(e: CustomEvent<number>) {
    page = e.detail;
    load();
    window.scrollTo(0, 0);
  }

  async function undislike(id: string) {
    await api.del(`/dislikes/tracks/${id}`);
    tracks = tracks.filter((t) => t.id !== id);
  }

  onMount(load);
</script>

<h1>Дизлайкнутое</h1>
<p class="muted">Эти треки скрыты во всех остальных разделах.</p>
{#if error}<p class="err">{error}</p>{/if}
{#if loading}
  <p class="muted">Загрузка…</p>
{:else if tracks.length === 0}
  <p class="muted">Список пуст.</p>
{:else}
  <table>
    <tbody>
      {#each tracks as t (t.id)}
        <tr>
          <td>{t.title}</td>
          <td class="muted">{t.artist_name ?? ''}</td>
          <td><button on:click={() => undislike(t.id)}>Убрать дизлайк</button></td>
        </tr>
      {/each}
    </tbody>
  </table>
  <Pager {page} limit={LIMIT} {total} on:page={onPage} />
{/if}

<style>
  .err {
    color: var(--danger);
  }
  .muted {
    color: var(--text-secondary);
  }
  table {
    width: 100%;
    border-collapse: collapse;
  }
  td {
    padding: 0.35rem 0.5rem;
    border-bottom: 1px solid var(--border);
  }
</style>
