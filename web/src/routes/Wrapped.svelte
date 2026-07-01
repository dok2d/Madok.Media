<script lang="ts">
  import { onMount } from 'svelte';
  import { push } from 'svelte-spa-router';
  import { api } from '../api/client';
  import type { Track } from '../api/types';
  import TrackList from '../lib/TrackList.svelte';
  import Crumbs from '../lib/Crumbs.svelte';
  import Icon from '../lib/Icon.svelte';
  import { engine } from '../audio/engine';

  interface WrappedArtist {
    id: string;
    name: string;
    plays: number;
    minutes: number;
  }
  interface WrappedGenre {
    id: string;
    name: string;
    plays: number;
  }
  interface Wrapped {
    kind: string;
    label: string;
    total_minutes: number;
    total_plays: number;
    total_tracks: number;
    top_tracks: Track[];
    top_artists: WrappedArtist[];
    top_genres: WrappedGenre[];
  }

  let year: Wrapped | null = null;
  let season: Wrapped | null = null;
  let loading = true;
  let error = '';
  let active: Wrapped | null = null;
  let saving = false;
  let savedName = '';

  onMount(async () => {
    try {
      const res = await api.get<{ year: Wrapped | null; season: Wrapped | null }>('/music/wrapped');
      year = res.year;
      season = res.season;
      active = year ?? season;
    } catch (e) {
      error = (e as Error).message;
    } finally {
      loading = false;
    }
  });

  async function save() {
    if (!active || saving) return;
    saving = true;
    savedName = '';
    try {
      const res = await api.post<{ id: string; name: string }>('/music/wrapped/save', {
        kind: active.kind,
      });
      savedName = res.name;
      push('/playlists/' + res.id);
    } catch (e) {
      error = (e as Error).message;
    } finally {
      saving = false;
    }
  }

  function fmtHours(min: number): string {
    if (min >= 120) return `${Math.round(min / 60)} ч`;
    return `${Math.round(min)} мин`;
  }
</script>

<Crumbs items={[{ title: 'Музыка', href: '#/music' }]} current="Итоги" />

{#if loading}
  <p class="muted">Загрузка…</p>
{:else if error}
  <p class="err">{error}</p>
{:else if !year && !season}
  <h1>Итоги</h1>
  <p class="muted">
    Итоги появляются 10 марта, 10 июня, 10 сентября и 10 декабря (итоги года — 10 декабря) и
    доступны до конца месяца.
  </p>
{:else}
  {#if year && season}
    <div class="tabs">
      <button class:active={active === year} on:click={() => (active = year)}>{year.label}</button>
      <button class:active={active === season} on:click={() => (active = season)}>{season.label}</button>
    </div>
  {/if}
  {#if active}
    <div class="hero">
      <h1><Icon name="trophy" size={22} /> {active.label}</h1>
      <div class="stats">
        <div class="stat">
          <span class="num">{fmtHours(active.total_minutes)}</span>
          <span class="lbl">в наушниках</span>
        </div>
        <div class="stat">
          <span class="num">{active.total_plays}</span>
          <span class="lbl">прослушиваний</span>
        </div>
        <div class="stat">
          <span class="num">{active.total_tracks}</span>
          <span class="lbl">разных треков</span>
        </div>
      </div>
      <div class="actions">
        <button
          class="primary"
          on:click={() => engine.playQueue(active?.top_tracks ?? [], 0)}
          disabled={!active.top_tracks.length}><Icon name="play" size={14} /> Слушать итоги</button
        >
        <button on:click={save} disabled={saving}>
          <Icon name="plus" size={14} />
          {saving ? 'Сохраняю…' : 'Сохранить плейлистом'}
        </button>
        {#if savedName}<span class="muted">Создан «{savedName}»</span>{/if}
      </div>
    </div>

    <div class="cols">
      {#if active.top_artists.length}
        <section>
          <h2>Исполнители {active.kind === 'year' ? 'года' : 'сезона'}</h2>
          <ol class="toplist">
            {#each active.top_artists as a (a.id)}
              <li>
                <a href={'#/music/artists/' + a.id}>{a.name}</a>
                <span class="muted">{a.plays} · {fmtHours(a.minutes)}</span>
              </li>
            {/each}
          </ol>
        </section>
      {/if}
      {#if active.top_genres.length}
        <section>
          <h2>Жанры</h2>
          <ol class="toplist">
            {#each active.top_genres as g (g.id)}
              <li>
                <a href={'#/music/genres/' + g.id}>{g.name}</a>
                <span class="muted">{g.plays}</span>
              </li>
            {/each}
          </ol>
        </section>
      {/if}
    </div>

    {#if active.top_tracks.length}
      <h2>Треки {active.kind === 'year' ? 'года' : 'сезона'}</h2>
      <TrackList tracks={active.top_tracks} compact />
    {:else}
      <p class="muted">За этот период прослушиваний не набралось.</p>
    {/if}
  {/if}
{/if}

<style>
  .tabs {
    display: flex;
    gap: 0.5rem;
    margin-bottom: 1rem;
  }
  .tabs button.active {
    background: var(--accent);
    color: var(--accent-text);
    border-color: var(--accent);
  }
  .hero {
    background: linear-gradient(135deg, var(--accent-active), var(--accent));
    color: var(--accent-text);
    border-radius: var(--radius-md);
    padding: var(--space-5);
    margin-bottom: var(--space-5);
    box-shadow: var(--shadow-2);
  }
  .hero h1 {
    margin: 0 0 var(--space-4);
    color: inherit;
  }
  .stats {
    display: flex;
    gap: var(--space-6);
    flex-wrap: wrap;
    margin-bottom: var(--space-4);
  }
  .stat {
    display: flex;
    flex-direction: column;
  }
  .stat .num {
    font-size: var(--fs-2xl);
    font-weight: var(--weight-bold);
    line-height: var(--leading-tight);
  }
  .stat .lbl {
    font-size: var(--fs-sm);
    opacity: 0.85;
  }
  .actions {
    display: flex;
    gap: var(--space-2);
    align-items: center;
    flex-wrap: wrap;
  }
  .actions button:not(.primary) {
    background: rgba(255, 255, 255, 0.15);
    color: #fff;
    border-color: transparent;
  }
  .actions button:not(.primary):hover {
    background: rgba(255, 255, 255, 0.28);
  }
  .actions .primary {
    background: #fff;
    color: var(--accent-active);
    border-color: #fff;
  }
  .cols {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(240px, 1fr));
    gap: var(--space-5);
    margin-bottom: var(--space-5);
    max-width: 720px;
  }
  .toplist {
    margin: 0;
    padding-left: 1.5rem;
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
  }
  .toplist li a {
    color: var(--text-primary);
    font-weight: var(--weight-semibold);
  }
  .toplist li a:hover {
    color: var(--accent);
  }
  .toplist li .muted {
    margin-left: 0.4rem;
    font-size: var(--fs-sm);
  }
</style>
