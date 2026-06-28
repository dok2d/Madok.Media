<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { ListResponse, Track } from '../api/types';

  let tracks: Track[] = [];
  let error = '';
  let loading = true;

  async function load() {
    loading = true;
    try {
      const res = await api.get<ListResponse<Track>>('/dislikes/tracks', { limit: 200 });
      tracks = res.data ?? [];
    } catch (e) {
      error = (e as Error).message;
    } finally {
      loading = false;
    }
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
