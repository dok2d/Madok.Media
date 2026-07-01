<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import Icon from '../lib/Icon.svelte';

  interface UT {
    id: string;
    path: string;
    title: string;
    artist?: string;
    album?: string;
    year?: number;
  }
  let tracks: UT[] = [];
  let error = '';

  async function load() {
    try {
      tracks = (await api.get<{ data: UT[] }>('/admin/unidentified', { limit: 100 })).data ?? [];
    } catch (e) {
      error = (e as Error).message;
    }
  }
  async function save(t: UT) {
    await api.patch(`/admin/tracks/${t.id}`, {
      title: t.title,
      artist: t.artist ?? '',
      album: t.album ?? '',
      year: t.year ?? 0,
    });
    await load();
  }
  onMount(load);
</script>

<p class="back"><a href="#/admin"><Icon name="arrow-left" size={14} /> Дашборд</a></p>
<h1>Не опознанные треки</h1>
<p class="muted subtitle">Треки без распознанных метаданных — заполните поля и сохраните.</p>
{#if error}<p class="err">{error}</p>{/if}
{#if tracks.length === 0}
  <p class="muted empty">Все треки опознаны.</p>
{:else}
  <div class="table-wrap">
    <table>
      <thead><tr><th>Путь</th><th>Название</th><th>Артист</th><th>Альбом</th><th>Год</th><th></th></tr></thead>
      <tbody>
        {#each tracks as t (t.id)}
          <tr>
            <td class="muted path">{t.path}</td>
            <td><input bind:value={t.title} /></td>
            <td><input bind:value={t.artist} /></td>
            <td><input bind:value={t.album} /></td>
            <td><input type="number" bind:value={t.year} style="width:5rem" /></td>
            <td><button class="primary" on:click={() => save(t)}>Сохранить</button></td>
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
{/if}

<style>
  .back {
    margin: 0 0 var(--space-2);
    font-size: var(--fs-sm);
  }
  .back a {
    color: var(--text-secondary);
  }
  h1 {
    margin-bottom: var(--space-1);
  }
  .subtitle {
    margin: 0 0 var(--space-4);
    font-size: var(--fs-sm);
  }
  .path {
    max-width: 240px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--fs-xs);
  }
  .table-wrap {
    overflow-x: auto;
  }
  table {
    width: 100%;
    border-collapse: collapse;
  }
  th,
  td {
    padding: 0.5rem 0.6rem;
    border-bottom: 1px solid var(--border);
    text-align: left;
  }
  thead th {
    color: var(--text-secondary);
    font-size: var(--fs-xs);
    font-weight: var(--weight-semibold);
    text-transform: uppercase;
    letter-spacing: 0.04em;
  }
  tbody tr:hover {
    background: var(--bg-secondary);
  }
  td input:not([type='number']) {
    width: 100%;
    min-width: 8rem;
  }
  .empty {
    text-align: center;
    padding: var(--space-6) 0;
  }
</style>
