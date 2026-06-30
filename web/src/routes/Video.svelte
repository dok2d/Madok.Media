<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { Section, VideoContainer, VideoItem } from '../api/types';

  interface Block {
    section: Section;
    containers: VideoContainer[];
    items: VideoItem[];
  }

  let recent: VideoItem[] = [];
  let blocks: Block[] = [];
  let error = '';

  onMount(async () => {
    try {
      const res = await api.get<{ recent: VideoItem[]; sections: Block[] }>('/video/home');
      recent = res.recent ?? [];
      blocks = res.sections ?? [];
    } catch (e) {
      error = (e as Error).message;
    }
  });

  const itemCover = (id: string) => `/api/v1/covers/${id}?size=512`;
  const contCover = (c: VideoContainer) => `/api/v1/covers/${c.cover_id ?? c.id}?size=512`;
</script>

<h1>Видео</h1>
{#if error}<p class="err">{error}</p>{/if}

{#if recent.length}
  <section>
    <h2>Недавно добавленное</h2>
    <div class="row">
      {#each recent as it (it.id)}
        <a class="cell" href={'#/video/items/' + it.id}>
          <div class="art" style={`background-image:url('${itemCover(it.id)}')`}></div>
          <span class="cap">{it.title}</span>
        </a>
      {/each}
    </div>
  </section>
{/if}

{#each blocks as b (b.section.id)}
  <section>
    <h2><a class="seclink" href={'#/video/sections/' + b.section.id}>{b.section.name} →</a></h2>
    <div class="row">
      {#each b.containers as c (c.id)}
        <a class="cell" href={'#/video/containers/' + c.id}>
          <div class="art" style={`background-image:url('${contCover(c)}')`}><span class="badge">🗀</span></div>
          <span class="cap">{c.title}</span>
        </a>
      {/each}
      {#each b.items as it (it.id)}
        <a class="cell" href={'#/video/items/' + it.id}>
          <div class="art" style={`background-image:url('${itemCover(it.id)}')`}></div>
          <span class="cap">{it.title}{#if it.year} ({it.year}){/if}</span>
        </a>
      {/each}
    </div>
  </section>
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
  section {
    margin-bottom: 1.5rem;
  }
  h2 {
    font-size: 1.1rem;
    margin: 0 0 0.6rem;
  }
  .seclink {
    color: var(--text-primary);
  }
  .seclink:hover {
    color: var(--accent);
  }
  .row {
    display: flex;
    gap: 1rem;
    overflow-x: auto;
    padding-bottom: 0.5rem;
  }
  .cell {
    flex: 0 0 auto;
    width: 150px;
    color: inherit;
    text-decoration: none;
  }
  .art {
    width: 150px;
    aspect-ratio: 2 / 3;
    border-radius: 8px;
    background-size: cover;
    background-position: center;
    background-color: var(--bg-secondary);
    position: relative;
  }
  .badge {
    position: absolute;
    top: 0.4rem;
    left: 0.4rem;
    font-size: 1.1rem;
  }
  .cap {
    display: block;
    margin-top: 0.35rem;
    font-size: 0.9rem;
    line-height: 1.2;
    overflow: hidden;
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
  }
  .cell:hover .cap {
    color: var(--accent);
  }
</style>
