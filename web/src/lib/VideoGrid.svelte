<script lang="ts">
  import type { VideoContainer, VideoItem } from '../api/types';

  export let containers: VideoContainer[] = [];
  export let items: VideoItem[] = [];
  export let display: string = 'grid'; // grid | tiles | table_preview | list

  // Containers and items share one display mode. Each becomes a uniform "entry"
  // so the chosen layout (posters / tiles / table / list) applies to both —
  // otherwise a series section (all containers) ignored display_type entirely.
  interface Entry {
    href: string;
    title: string;
    cover: string;
    year?: number;
    folder: boolean;
  }
  $: entries = [
    ...containers.map((c): Entry => ({
      href: '#/video/containers/' + c.id,
      title: c.title,
      cover: `/api/v1/covers/${c.cover_id ?? c.id}?size=512`,
      folder: true,
    })),
    ...items.map((it): Entry => ({
      href: '#/video/items/' + it.id,
      title: it.title,
      cover: `/api/v1/covers/${it.id}?size=512`,
      year: it.year,
      folder: false,
    })),
  ];

  function hideBroken(e: Event) {
    (e.currentTarget as HTMLImageElement).style.visibility = 'hidden';
  }
</script>

{#if entries.length === 0}
  <p class="muted">Здесь пока пусто.</p>
{:else if display === 'table_preview'}
  <table class="tbl">
    <tbody>
      {#each entries as e (e.href)}
        <tr>
          <td class="thumb">
            <a href={e.href}><img src={e.cover} alt="" loading="lazy" on:error={hideBroken} /></a>
          </td>
          <td><a href={e.href}>{e.folder ? '🗀 ' : ''}{e.title}{#if e.year} ({e.year}){/if}</a></td>
        </tr>
      {/each}
    </tbody>
  </table>
{:else if display === 'list'}
  <ul class="list">
    {#each entries as e (e.href)}
      <li><a href={e.href}>{e.folder ? '🗀 ' : ''}{e.title}{#if e.year} ({e.year}){/if}</a></li>
    {/each}
  </ul>
{:else}
  <!-- grid (posters) / tiles (16:9) -->
  <div class="grid" class:posters={display !== 'tiles'} class:tiles={display === 'tiles'}>
    {#each entries as e (e.href)}
      <a class="poster" href={e.href}>
        <div class="art" class:wide={display === 'tiles'} style={`background-image:url('${e.cover}')`}>
          {#if e.folder}<span class="badge">🗀</span>{/if}
        </div>
        <span class="cap">{e.title}{#if e.year} ({e.year}){/if}</span>
      </a>
    {/each}
  </div>
{/if}

<style>
  .muted {
    color: var(--text-secondary);
  }
  .grid {
    display: grid;
    gap: 1rem;
    margin-bottom: 1rem;
  }
  .posters {
    grid-template-columns: repeat(auto-fill, minmax(160px, 1fr));
  }
  .tiles {
    grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
  }
  .poster {
    display: block;
    color: inherit;
    text-decoration: none;
  }
  .poster .art {
    aspect-ratio: 2 / 3;
    border-radius: 8px;
    background-size: cover;
    background-position: center;
    background-color: var(--bg-secondary);
    display: grid;
    place-items: center;
    position: relative;
  }
  .poster .art.wide {
    aspect-ratio: 16 / 9;
  }
  .poster .badge {
    position: absolute;
    top: 0.4rem;
    left: 0.4rem;
    font-size: 1.1rem;
  }
  .poster .cap {
    display: block;
    margin-top: 0.35rem;
    font-size: 0.9rem;
    line-height: 1.2;
  }
  .poster:hover .cap {
    color: var(--accent);
  }
  .list {
    list-style: none;
    padding: 0;
  }
  .list li {
    padding: 0.4rem 0;
    border-bottom: 1px solid var(--border);
  }
  .list a,
  .tbl a {
    color: inherit;
    text-decoration: none;
  }
  .list a:hover,
  .tbl a:hover {
    color: var(--accent);
  }
  .tbl {
    width: 100%;
    border-collapse: collapse;
  }
  .tbl td {
    padding: 0.4rem 0.5rem;
    border-bottom: 1px solid var(--border);
    vertical-align: middle;
  }
  .tbl .thumb {
    width: 140px;
  }
  .tbl .thumb img {
    width: 140px;
    aspect-ratio: 16 / 9;
    object-fit: cover;
    border-radius: 6px;
    display: block;
  }
</style>
