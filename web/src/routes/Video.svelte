<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { Section } from '../api/types';

  let sections: Section[] = [];
  let error = '';

  onMount(async () => {
    try {
      sections = (await api.get<{ data: Section[] }>('/sections', { domain: 'video' })).data ?? [];
    } catch (e) {
      error = (e as Error).message;
    }
  });
</script>

<h1>Видео</h1>
{#if error}<p class="err">{error}</p>{/if}

{#if sections.length}
  <div class="grid">
    {#each sections as s (s.id)}
      <a class="card" href={'#/video/sections/' + s.id}>
        <div class="ico">🎬</div>
        <div class="meta">
          <div class="name">{s.name}</div>
          <div class="cnt">{s.item_count} элем.</div>
        </div>
      </a>
    {/each}
  </div>
{:else if !error}
  <p class="muted">
    Разделов видео пока нет. Создайте их в <a href="#/admin/sections">админке → Разделы</a> и назначьте
    папки в <a href="#/admin/scanner">Сканере</a>.
  </p>
{/if}

<style>
  .err {
    color: var(--danger);
  }
  .muted {
    color: var(--text-secondary);
    max-width: 640px;
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(200px, 1fr));
    gap: 1rem;
  }
  .card {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    padding: 1rem;
    border: 1px solid var(--border);
    border-radius: 10px;
    background: var(--bg-secondary);
    color: var(--text-primary);
    text-decoration: none;
  }
  .card:hover {
    border-color: var(--accent);
  }
  .ico {
    font-size: 1.6rem;
  }
  .name {
    font-weight: 600;
  }
  .cnt {
    color: var(--text-secondary);
    font-size: 0.85rem;
  }
</style>
