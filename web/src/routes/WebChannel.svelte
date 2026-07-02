<script lang="ts">
  import { coverFallback } from '../lib/coverFallback';
  import { api } from '../api/client';
  import { totalKeeper } from '../lib/pagedList';
  import Crumbs from '../lib/Crumbs.svelte';
  import type { ListResponse, Movie } from '../api/types';
  import Pager from '../lib/Pager.svelte';
  import VideoCard from '../lib/VideoCard.svelte';
  import Icon from '../lib/Icon.svelte';

  export let params: { channel?: string } = {};
  // svelte-spa-router already URL-decodes params; a second decodeURIComponent
  // threw on channels containing '%'.
  $: channel = params.channel ?? '';

  const LIMIT = 60;
  let videos: Movie[] = [];
  let page = 0;
  let total = 0;
  let error = '';
  // View mode persisted across visits.
  let view: 'grid' | 'table' = (localStorage.getItem('webView') as 'grid' | 'table') || 'grid';
  function setView(v: 'grid' | 'table') {
    view = v;
    localStorage.setItem('webView', v);
  }

  const tk = totalKeeper();
  async function load() {
    try {
      const res = await api.get<ListResponse<Movie>>('/web/videos', {
        channel,
        limit: LIMIT,
        offset: page * LIMIT,
        ...tk.countParam(channel),
      });
      videos = res.data ?? [];
      total = tk.absorb(channel, res.total);
    } catch (e) {
      error = (e as Error).message;
    }
  }
  function onPage(e: CustomEvent<number>) {
    page = e.detail;
    load();
    window.scrollTo(0, 0);
  }
  // Load on channel change (router reuses the component between channels).
  let loadedChannel: string | null = null;
  $: if (channel !== loadedChannel) {
    loadedChannel = channel;
    page = 0;
    void load();
  }
</script>

<Crumbs items={[{ title: 'Веб-каналы', href: '#/video/web' }]} current={channel} />
<div class="head">
  <h1>{channel}</h1>
  <div class="views">
    <button class:active={view === 'grid'} on:click={() => setView('grid')} title="Плитка"><Icon name="grid" size={14} /> Плитка</button>
    <button class:active={view === 'table'} on:click={() => setView('table')} title="Таблица"><Icon name="list" size={14} /> Таблица</button>
  </div>
</div>
{#if error}<p class="err">{error}</p>{/if}

{#if view === 'grid'}
  <div class="grid">
    {#each videos as v (v.id)}
      <VideoCard id={v.id} title={v.title} hasPoster={!!v.poster_path} />
    {/each}
  </div>
{:else}
  <table class="tbl">
    <tbody>
      {#each videos as v (v.id)}
        <tr>
          <td class="thumb">
            <a href={'#/video/movies/' + v.id}>
              {#if v.poster_path}
                <img src={`/api/v1/covers/${v.id}?size=512`} alt="" loading="lazy" use:coverFallback={'film'} />
              {:else}
                <span class="ph"><Icon name="play" size={18} /></span>
              {/if}
            </a>
          </td>
          <td><a href={'#/video/movies/' + v.id}>{v.title}</a></td>
        </tr>
      {/each}
    </tbody>
  </table>
{/if}
<Pager {page} limit={LIMIT} {total} on:page={onPage} />

<style>
  .head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 1rem;
    flex-wrap: wrap;
  }
  .views {
    display: flex;
    gap: 0.4rem;
  }
  .views button.active {
    background: var(--accent);
    color: #fff;
  }
  .err {
    color: var(--danger);
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
    gap: 1rem;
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
    width: 160px;
  }
  .tbl .thumb a {
    display: block;
    aspect-ratio: 16 / 9;
    background: var(--bg-secondary);
    border-radius: 4px;
    overflow: hidden;
  }
  .tbl .thumb img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .tbl .ph {
    display: flex;
    align-items: center;
    justify-content: center;
    height: 100%;
    color: var(--text-secondary);
  }
</style>
