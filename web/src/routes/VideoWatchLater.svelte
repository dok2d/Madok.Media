<script lang="ts">
  // Полный список «Смотреть позже». Закладка на карточке (та же, что и везде)
  // убирает элемент — список реагирует сразу, без перезагрузки.
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { MediaNode } from '../api/types';
  import MediaGrid from '../lib/MediaGrid.svelte';
  import Crumbs from '../lib/Crumbs.svelte';
  import { wlItems, wlContainers, ensureWatchLater } from '../stores/watchlater';

  let nodes: MediaNode[] = [];
  let loading = true;
  let error = '';

  onMount(async () => {
    await ensureWatchLater();
    try {
      nodes = (await api.get<{ data: MediaNode[] }>('/video/watch-later')).data ?? [];
    } catch (e) {
      error = (e as Error).message;
    } finally {
      loading = false;
    }
  });

  // Live-фильтрация по сторам: сняли закладку — карточка исчезла.
  $: shown = nodes.filter((n) =>
    n.kind === 'group' ? $wlContainers.has(n.id ?? '') : $wlItems.has(n.id ?? ''),
  );
</script>

<Crumbs items={[{ title: 'Видео', href: '#/video' }]} current="Смотреть позже" />
<h1>Смотреть позже {#if shown.length}<span class="count">{shown.length}</span>{/if}</h1>
{#if error}<p class="err">{error}</p>{/if}

{#if loading}
  <p class="muted">Загрузка…</p>
{:else if !shown.length}
  <p class="muted empty">
    Список пуст. Отмечайте фильмы и сериалы закладкой на карточке — они соберутся здесь.
  </p>
{:else}
  <MediaGrid groups={shown.filter((n) => n.kind === 'group')} leaves={shown.filter((n) => n.kind === 'leaf')} display="tiles" />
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
