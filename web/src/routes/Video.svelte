<script lang="ts">
  import { onMount } from 'svelte';
  import { swr } from '../lib/swr';
  import { api } from '../api/client';
  import type { HomeBlock, MediaNode } from '../api/types';
  import MediaRow from '../lib/MediaRow.svelte';

  let recent: MediaNode[] = [];
  let cont: MediaNode[] = [];
  let watchLater: MediaNode[] = [];
  let discover: MediaNode[] = [];
  let blocks: HomeBlock[] = [];
  let error = '';

  onMount(async () => {
    type Home = {
      recent: MediaNode[];
      continue?: MediaNode[];
      watch_later?: MediaNode[];
      discover?: MediaNode[];
      sections: HomeBlock[];
    };
    // Снапшот последнего ответа рисуется мгновенно, свежий — фоном.
    await swr<Home>(
      'video:home',
      () => api.get('/video/home'),
      (res) => {
        recent = res.recent ?? [];
        cont = res.continue ?? [];
        watchLater = res.watch_later ?? [];
        discover = res.discover ?? [];
        blocks = res.sections ?? [];
      },
    ).catch((e) => (error = (e as Error).message));
  });
</script>

<h1>Видео</h1>
{#if error}<p class="err">{error}</p>{/if}

{#if cont.length}
  <MediaRow
    title="Продолжить просмотр"
    nodes={cont}
    href="#/video/continue"
    removable
    onRemove={(n) => (cont = cont.filter((x) => x.id !== n.id))}
  />
{/if}
{#if watchLater.length}
  <MediaRow title="Смотреть позже" nodes={watchLater} href="#/video/watch-later" />
{/if}
{#each blocks as b (b.section.id)}
  <MediaRow title={b.section.name} nodes={b.nodes} href={'#/video/sections/' + b.section.id} />
{/each}

{#if discover.length}
  <MediaRow title="Открыть новое" nodes={discover} />
{/if}

{#if recent.length}
  <MediaRow title="Недавно добавленное" nodes={recent} />
{/if}

{#if !recent.length && !cont.length && !discover.length && !blocks.length && !error}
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
