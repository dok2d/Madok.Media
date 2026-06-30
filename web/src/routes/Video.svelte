<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { HomeBlock, MediaNode } from '../api/types';
  import MediaRow from '../lib/MediaRow.svelte';

  let recent: MediaNode[] = [];
  let blocks: HomeBlock[] = [];
  let error = '';

  onMount(async () => {
    try {
      const res = await api.get<{ recent: MediaNode[]; sections: HomeBlock[] }>('/video/home');
      recent = res.recent ?? [];
      blocks = res.sections ?? [];
    } catch (e) {
      error = (e as Error).message;
    }
  });
</script>

<h1>Видео</h1>
{#if error}<p class="err">{error}</p>{/if}

{#if recent.length}
  <MediaRow title="Недавно добавленное" nodes={recent} />
{/if}

{#each blocks as b (b.section.id)}
  <MediaRow title={b.section.name} nodes={b.nodes} href={'#/video/sections/' + b.section.id} />
{/each}

{#if !recent.length && !blocks.length && !error}
  <p class="muted">
    Контента пока нет. Создайте видео-раздел в <a href="#/admin/sections">админке → Разделы</a> и назначьте
    папку в <a href="#/admin/scanner">Сканере</a>.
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
</style>
