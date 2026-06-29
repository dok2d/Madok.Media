<script lang="ts">
  import { onMount } from 'svelte';
  import { user, logout, bootstrap, avatarVersion } from '../stores/auth';
  import { theme, setTheme, type Theme } from '../stores/theme';
  import { api } from '../api/client';
  import Avatar from '../lib/Avatar.svelte';
  import { alertModal } from '../lib/modal';
  import { engine } from '../audio/engine';
  import { player } from '../stores/player';

  const themes: Theme[] = ['light', 'dark', 'system'];

  // Playback settings (live via the audio engine; persisted to localStorage).
  function onPlaybackMode(e: Event) {
    engine.setPlaybackMode((e.target as HTMLSelectElement).value as 'normal' | 'gapless' | 'crossfade');
  }
  function onCrossfade(e: Event) {
    engine.setCrossfadeSeconds(Number((e.target as HTMLInputElement).value));
  }
  function onReplayGain(e: Event) {
    engine.setReplayGainMode((e.target as HTMLSelectElement).value as 'off' | 'track' | 'album');
  }

  let avatarInput: HTMLInputElement;
  let avatarBusy = false;
  async function uploadAvatar(e: Event) {
    const file = (e.target as HTMLInputElement).files?.[0];
    if (!file) return;
    if (!file.type.startsWith('image/')) {
      await alertModal('Выберите изображение.');
      return;
    }
    if (file.size > 2 * 1024 * 1024) {
      await alertModal('Файл больше 2 МБ.');
      return;
    }
    avatarBusy = true;
    try {
      const res = await fetch('/api/v1/users/me/avatar', {
        method: 'PUT',
        credentials: 'include',
        headers: { 'Content-Type': file.type },
        body: file,
      });
      if (!res.ok) throw new Error('upload failed');
      avatarVersion.update((n) => n + 1);
      await bootstrap();
    } catch {
      await alertModal('Не удалось загрузить аватар.');
    } finally {
      avatarBusy = false;
    }
  }
  async function resetAvatar() {
    avatarBusy = true;
    try {
      await api.del('/users/me/avatar');
      avatarVersion.update((n) => n + 1);
      await bootstrap();
    } finally {
      avatarBusy = false;
    }
  }

  function onThemeChange(e: Event) {
    setTheme((e.target as HTMLSelectElement).value as Theme);
  }

  let lastfm = { enabled: false, connected: false };
  async function loadLastfm() {
    try {
      lastfm = await api.get<{ enabled: boolean; connected: boolean }>('/users/me/lastfm/status');
    } catch {
      /* ignore */
    }
  }
  async function connectLastfm() {
    const res = await api.post<{ url: string }>('/users/me/lastfm/auth-url');
    window.location.href = res.url;
  }
  async function disconnectLastfm() {
    await api.del('/users/me/lastfm/session');
    await loadLastfm();
  }
  onMount(loadLastfm);
</script>

<h1>Профиль</h1>
<div class="card">
  {#if $user}
    <div class="who">
      <Avatar userId={$user.id} username={$user.username} hasAvatar={$user.has_avatar} size={72} />
      <div>
        <p><strong>{$user.username}</strong></p>
        <p class="muted">{$user.role}</p>
        <div class="avbtns">
          <button on:click={() => avatarInput.click()} disabled={avatarBusy}>Загрузить фото</button>
          {#if $user.has_avatar}
            <button on:click={resetAvatar} disabled={avatarBusy}>Сбросить</button>
          {/if}
        </div>
        <input
          type="file"
          accept="image/*"
          bind:this={avatarInput}
          on:change={uploadAvatar}
          style="display:none"
        />
      </div>
    </div>
  {/if}

  <label>
    Тема
    <select value={$theme} on:change={onThemeChange}>
      {#each themes as t}<option value={t}>{t}</option>{/each}
    </select>
  </label>

  <button on:click={logout}>Выйти</button>
</div>

<div class="card">
  <h2>Воспроизведение</h2>
  <label>
    Режим перехода
    <select value={$player.playbackMode} on:change={onPlaybackMode}>
      <option value="normal">Обычный (пауза между треками)</option>
      <option value="gapless">Без пауз (gapless)</option>
      <option value="crossfade">Кроссфейд</option>
    </select>
  </label>
  {#if $player.playbackMode === 'crossfade'}
    <label>
      Длительность кроссфейда: {$player.crossfadeSeconds} с
      <input type="range" min="1" max="12" step="1" value={$player.crossfadeSeconds} on:input={onCrossfade} />
    </label>
  {/if}
  <label>
    ReplayGain (нормализация громкости)
    <select value={$player.replayGainMode} on:change={onReplayGain}>
      <option value="off">Выключено</option>
      <option value="track">По треку</option>
      <option value="album">По альбому</option>
    </select>
  </label>
</div>

<div class="card">
  <h2>Last.fm</h2>
  {#if !lastfm.enabled}
    <p class="muted">
      Скробблинг не настроен на сервере. Задайте <code>LASTFM_API_KEY</code> и
      <code>LASTFM_API_SECRET</code> в <code>containers/.env</code> и перезапустите сервис.
    </p>
  {:else if lastfm.connected}
    <p class="muted">Подключено — прослушивания скробблятся.</p>
    <button on:click={disconnectLastfm}>Отключить</button>
  {:else}
    <p class="muted">Подключите аккаунт, чтобы отправлять скроблы.</p>
    <button class="primary" on:click={connectLastfm}>Подключить Last.fm</button>
  {/if}
</div>

<style>
  .card {
    max-width: 480px;
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
  }
  label {
    display: flex;
    gap: 0.5rem;
    align-items: center;
  }
  .who {
    display: flex;
    gap: 1rem;
    align-items: center;
  }
  .who p {
    margin: 0;
  }
  .muted {
    color: var(--text-secondary);
  }
  .avbtns {
    display: flex;
    gap: 0.5rem;
    margin-top: 0.4rem;
  }
</style>
