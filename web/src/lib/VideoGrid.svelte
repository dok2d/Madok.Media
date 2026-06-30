<script lang="ts">
  import type { VideoContainer, VideoItem } from '../api/types';

  export let containers: VideoContainer[] = [];
  export let items: VideoItem[] = [];
  export let display: string = 'grid'; // grid | tiles | table | list

  function cover(c: VideoContainer): string {
    return `/api/v1/covers/${c.cover_id ?? c.id}?size=512`;
  }
</script>

{#if containers.length === 0 && items.length === 0}
  <p class="muted">Здесь пока пусто.</p>
{/if}

{#if containers.length}
  <div class="grid posters">
    {#each containers as c (c.id)}
      <a class="poster" href={'#/video/containers/' + c.id}>
        <div class="art" style={`background-image:url('${cover(c)}')`}>
          <span class="badge">🗀</span>
        </div>
        <span class="cap">{c.title}</span>
      </a>
    {/each}
  </div>
{/if}

{#if items.length}
  {#if display === 'table' || display === 'table_preview'}
    <table class="tbl">
      <tbody>
        {#each items as it (it.id)}
          <tr>
            <td class="thumb">
              <a href={'#/video/items/' + it.id}>
                {#if it.poster_path}<img src={`/api/v1/covers/${it.id}?size=512`} alt="" loading="lazy" />
                {:else}<span class="ph">▶</span>{/if}
              </a>
            </td>
            <td><a href={'#/video/items/' + it.id}>{it.title}{#if it.year} ({it.year}){/if}</a></td>
          </tr>
        {/each}
      </tbody>
    </table>
  {:else if display === 'list'}
    <ul class="list">
      {#each items as it (it.id)}
        <li><a href={'#/video/items/' + it.id}>{it.title}{#if it.year} ({it.year}){/if}</a></li>
      {/each}
    </ul>
  {:else}
    <!-- grid (posters) / tiles (16:9) -->
    <div class="grid" class:posters={display !== 'tiles'} class:tiles={display === 'tiles'}>
      {#each items as it (it.id)}
        <a class="poster" href={'#/video/items/' + it.id}>
          <div class="art" class:wide={display === 'tiles'} style={it.poster_path ? `background-image:url('/api/v1/covers/${it.id}?size=512')` : ''}>
            {#if !it.poster_path}<span class="ph">▶</span>{/if}
          </div>
          <span class="cap">{it.title}{#if it.year} ({it.year}){/if}</span>
        </a>
      {/each}
    </div>
  {/if}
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
  .poster .ph {
    font-size: 2rem;
    color: var(--text-secondary);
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
  .tbl .ph {
    color: var(--text-secondary);
  }
</style>
