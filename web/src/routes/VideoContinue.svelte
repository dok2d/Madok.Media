<script lang="ts">
  // Полный список «Продолжить просмотр»: карточка тайтла (сериал или фильм),
  // ссылка — на актуальную серию; досмотренное не показывается.
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { MediaNode } from '../api/types';
  import MediaGrid from '../lib/MediaGrid.svelte';
  import Crumbs from '../lib/Crumbs.svelte';

  let nodes: MediaNode[] = [];
  let loading = true;
  let error = '';

  onMount(async () => {
    try {
      nodes = (await api.get<{ data: MediaNode[] }>('/video/continue')).data ?? [];
    } catch (e) {
      error = (e as Error).message;
    } finally {
      loading = false;
    }
  });
</script>

<Crumbs items={[{ title: 'Видео', href: '#/video' }]} current="Продолжить просмотр" />
<h1>Продолжить просмотр {#if nodes.length}<span class="count">{nodes.length}</span>{/if}</h1>
{#if error}<p class="err">{error}</p>{/if}

{#if loading}
  <p class="muted">Загрузка…</p>
{:else if !nodes.length}
  <p class="muted empty">Пока нечего продолжать — начните что-нибудь смотреть.</p>
{:else}
  <MediaGrid
    groups={[]}
    leaves={nodes}
    display="tiles"
    removable
    onRemove={(n) => (nodes = nodes.filter((x) => x.id !== n.id))}
  />
{/if}

<style>
  .count {
    font-size: var(--fs-sm);
    font-weight: 400;
    color: var(--text-secondary);
    margin-left: 0.35rem;
  }
  .err {
    color: var(--danger);
  }
  .empty {
    text-align: center;
    padding: var(--space-6) 0;
  }
</style>
