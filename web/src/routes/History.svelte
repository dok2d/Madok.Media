<script lang="ts">
  import { coverFallback } from '../lib/coverFallback';
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import { engine } from '../audio/engine';
  import type { Track } from '../api/types';
  import Icon from '../lib/Icon.svelte';
  import ArtistLinks from '../lib/ArtistLinks.svelte';
  import { fmtDurationBlank } from '../lib/format';
  import { confirmModal } from '../lib/modal';

  interface Entry {
    started_at: string;
    played_seconds: number;
    completed: boolean;
    context_type?: string;
    track_id: string;
    title: string;
    artist_id?: string;
    artist_name?: string;
    album_id?: string;
    duration_seconds?: number;
  }

  const LIMIT = 100;
  let entries: Entry[] = [];
  let offset = 0;
  let loading = true;
  let done = false;
  let error = '';

  async function load(more = false) {
    loading = true;
    try {
      const r = await api.get<{ data: Entry[] }>('/users/me/history', { limit: LIMIT, offset });
      const batch = r.data ?? [];
      entries = more ? [...entries, ...batch] : batch;
      offset += batch.length;
      done = batch.length < LIMIT;
    } catch (e) {
      error = (e as Error).message;
    } finally {
      loading = false;
    }
  }

  const CTX_LABEL: Record<string, string> = {
    playlist: 'плейлист',
    album: 'альбом',
    artist: 'исполнитель',
    shuffle: 'перемешивание',
    search: 'поиск',
    smart: 'smart',
    recommend: 'рекомендации',
    wave: 'волна',
  };

  function dayKey(iso: string): string {
    const d = new Date(iso);
    const today = new Date();
    const yest = new Date(today.getTime() - 86400000);
    const same = (a: Date, b: Date) =>
      a.getFullYear() === b.getFullYear() && a.getMonth() === b.getMonth() && a.getDate() === b.getDate();
    if (same(d, today)) return 'Сегодня';
    if (same(d, yest)) return 'Вчера';
    return d.toLocaleDateString(undefined, { day: 'numeric', month: 'long', year: 'numeric' });
  }
  function timeOf(iso: string): string {
    return new Date(iso).toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' });
  }
  // Group consecutive entries by day (list already sorted desc).
  $: grouped = entries.reduce<{ day: string; items: Entry[] }[]>((acc, e) => {
    const day = dayKey(e.started_at);
    const last = acc[acc.length - 1];
    if (last && last.day === day) last.items.push(e);
    else acc.push({ day, items: [e] });
    return acc;
  }, []);

  // Erases ALL plays of the track — an accidental background listen otherwise
  // keeps feeding the taste profile (wave, top genres, most played).
  async function removeFromHistory(e: Entry) {
    if (
      !(await confirmModal(
        `Удалить «${e.title}» из истории? Сотрутся ВСЕ его прослушивания — рекомендации и волна перестанут его учитывать.`,
        { ok: 'Удалить', danger: true },
      ))
    )
      return;
    await api.del(`/users/me/history/tracks/${e.track_id}`);
    entries = entries.filter((x) => x.track_id !== e.track_id);
  }

  function play(e: Entry) {
    void engine.playQueue(
      [{ id: e.track_id, title: e.title, artist_id: e.artist_id, artist_name: e.artist_name, album_id: e.album_id } as Track],
      0,
    );
  }

  onMount(() => load());
</script>

<h1>История прослушиваний</h1>
{#if error}<p class="err">{error}</p>{/if}

{#if loading && !entries.length}
  <div class="skels">{#each Array(8) as _, i (i)}<div class="skeleton row"></div>{/each}</div>
{:else if !entries.length}
  <p class="muted empty">История пуста — включите что-нибудь!</p>
{:else}
  {#each grouped as g (g.day)}
    <h2>{g.day}</h2>
    <ul class="list">
      {#each g.items as e, i (e.track_id + e.started_at + i)}
        <li>
          <button class="cov" title="Воспроизвести" on:click={() => play(e)}>
            {#if e.album_id}
              <img src={`/api/v1/covers/${e.album_id}?size=128`} alt="" loading="lazy" use:coverFallback={'music'} />
            {:else}
              <span class="ph"><Icon name="music" size={14} /></span>
            {/if}
          </button>
          <div class="what">
            <span class="t">
              {#if e.album_id}
                <a href={`#/music/albums/${e.album_id}?track=${e.track_id}`}>{e.title}</a>
              {:else}{e.title}{/if}
            </span>
            <span class="sub muted">
              <ArtistLinks artistId={e.artist_id} artistName={e.artist_name} muted />
              {#if e.context_type} · {CTX_LABEL[e.context_type] ?? e.context_type}{/if}
            </span>
          </div>
          <span class="when muted">
            {#if !e.completed && e.duration_seconds && e.played_seconds < e.duration_seconds * 0.9}
              <span class="part" title="Прослушано частично"
                >{fmtDurationBlank(e.played_seconds)} из {fmtDurationBlank(e.duration_seconds)}</span
              >
            {/if}
            {timeOf(e.started_at)}
          </span>
          <button
            class="rm"
            title="Удалить из истории (сотрутся все прослушивания трека)"
            on:click={() => removeFromHistory(e)}><Icon name="x" size={14} /></button
          >
        </li>
      {/each}
    </ul>
  {/each}
  {#if !done}
    <button class="more" on:click={() => load(true)} disabled={loading}>
      {loading ? 'Загрузка…' : 'Показать ещё'}
    </button>
  {/if}
{/if}

<style>
  h2 {
    margin-top: var(--space-5);
    color: var(--text-secondary);
    font-size: var(--fs-sm);
    text-transform: uppercase;
    letter-spacing: 0.05em;
  }
  .list {
    list-style: none;
    padding: 0;
    margin: 0;
  }
  li {
    display: flex;
    align-items: center;
    gap: var(--space-3);
    padding: 0.4rem 0;
    border-bottom: 1px solid var(--border);
    min-width: 0;
  }
  .cov {
    flex: 0 0 auto;
    width: 40px;
    height: 40px;
    padding: 0;
    border: none;
    background: none;
    border-radius: var(--radius-xs);
    overflow: hidden;
  }
  .cov img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .cov .ph {
    display: grid;
    place-items: center;
    width: 100%;
    height: 100%;
    background: var(--bg-secondary);
    color: var(--text-secondary);
  }
  .what {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
  }
  .t {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .t a {
    color: var(--text-primary);
  }
  .t a:hover {
    color: var(--accent);
  }
  .sub {
    font-size: var(--fs-xs);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .when {
    flex: 0 0 auto;
    font-size: var(--fs-xs);
    display: flex;
    gap: var(--space-2);
    align-items: baseline;
  }
  .part {
    color: var(--warning);
  }
  .rm {
    flex: 0 0 auto;
    background: none;
    border: none;
    padding: 0.3rem;
    min-width: 28px;
    min-height: 28px;
    border-radius: var(--radius-pill);
    color: var(--text-secondary);
    opacity: 0.35;
  }
  li:hover .rm {
    opacity: 1;
  }
  .rm:hover {
    color: var(--danger);
  }
  .more {
    margin: var(--space-4) 0;
  }
  .empty {
    text-align: center;
    padding: var(--space-6) 0;
  }
  .skels {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }
  .skeleton.row {
    height: 52px;
  }
</style>
