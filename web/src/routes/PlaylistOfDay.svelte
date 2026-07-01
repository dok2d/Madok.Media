<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { Track } from '../api/types';
  import { engine } from '../audio/engine';
  import TrackList from '../lib/TrackList.svelte';
  import Icon from '../lib/Icon.svelte';

  let tracks: Track[] = [];
  let error = '';

  onMount(async () => {
    try {
      tracks = (await api.get<{ playlist_of_day: Track[] }>('/music/home')).playlist_of_day ?? [];
    } catch (e) {
      error = (e as Error).message;
    }
  });
</script>

<h1>Плейлист дня</h1>
<p class="muted">Подобран по жанрам и трекам, которые вы слушаете и любите. Обновляется каждый день в 6:00.</p>
{#if error}<p class="err">{error}</p>{/if}

{#if tracks.length}
  <div class="actions">
    <button class="primary" on:click={() => engine.playQueue(tracks, 0)}><Icon name="play" size={14} /> Воспроизвести</button>
    <button on:click={() => engine.appendToQueue(tracks)}>В очередь</button>
  </div>
  <TrackList {tracks} />
{:else if !error}
  <p class="muted">Пока недостаточно истории прослушивания для подборки.</p>
{/if}

<style>
  .muted {
    color: var(--text-secondary);
  }
  .err {
    color: var(--danger);
  }
  .actions {
    display: flex;
    gap: 0.5rem;
    margin: 0.5rem 0 1rem;
  }
</style>
