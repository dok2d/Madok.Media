<script lang="ts">
  import { onMount } from 'svelte';
  import { user, logout, bootstrap, avatarVersion } from '../stores/auth';
  import { theme, setTheme, type Theme } from '../stores/theme';
  import { api } from '../api/client';
  import Avatar from '../lib/Avatar.svelte';
  import Icon from '../lib/Icon.svelte';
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

{#if $user}
  <div class="hero card">
    <Avatar userId={$user.id} username={$user.username} hasAvatar={$user.has_avatar} size={88} />
    <div class="whoinfo">
      <span class="uname">{$user.username}</span>
      <span class="badge" class:admin={$user.role === 'admin'}>
        {$user.role === 'admin' ? 'администратор' : 'пользователь'}
      </span>
      <div class="avbtns">
        <button on:click={() => avatarInput.click()} disabled={avatarBusy}>Загрузить фото</button>
        {#if $user.has_avatar}
          <button on:click={resetAvatar} disabled={avatarBusy}>Сбросить</button>
        {/if}
        <button class="out" on:click={logout}>Выйти</button>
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

<div class="cards">
  <div class="card">
    <h2>Интерфейс</h2>
    <label>
      <span class="lbl">Тема</span>
      <select value={$theme} on:change={onThemeChange}>
        <option value="light">Светлая</option>
        <option value="dark">Тёмная</option>
        <option value="system">Как в системе</option>
      </select>
    </label>
  </div>

  <div class="card">
    <h2>Воспроизведение</h2>
    <label>
      <span class="lbl">Режим перехода</span>
      <select value={$player.playbackMode} on:change={onPlaybackMode}>
        <option value="normal">Обычный (пауза между треками)</option>
        <option value="gapless">Без пауз (gapless)</option>
        <option value="crossfade">Кроссфейд</option>
      </select>
    </label>
    {#if $player.playbackMode === 'crossfade'}
      <label>
        <span class="lbl">Кроссфейд: {$player.crossfadeSeconds} с</span>
        <input type="range" min="1" max="12" step="1" value={$player.crossfadeSeconds} on:input={onCrossfade} />
      </label>
    {/if}
    <label>
      <span class="lbl">ReplayGain (нормализация громкости)</span>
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
      <p class="lfmstate on"><Icon name="check" size={14} /> Подключено — прослушивания скробблятся.</p>
      <div><button on:click={disconnectLastfm}>Отключить</button></div>
    {:else}
      <p class="muted">Подключите аккаунт, чтобы отправлять скроблы.</p>
      <div><button class="primary" on:click={connectLastfm}>Подключить Last.fm</button></div>
    {/if}
  </div>
</div>

<style>
  .hero {
    display: flex;
    gap: var(--space-4);
    align-items: center;
    max-width: 640px;
    margin-bottom: var(--space-4);
    background: var(--bg-elevated);
    box-shadow: var(--shadow-1);
  }
  .whoinfo {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
    min-width: 0;
  }
  .uname {
    font-size: var(--fs-lg);
    font-weight: var(--weight-semibold);
  }
  .badge {
    align-self: flex-start;
    font-size: var(--fs-xs);
    color: var(--text-secondary);
    background: var(--bg-secondary);
    border: 1px solid var(--border);
    padding: 0.1rem 0.5rem;
    border-radius: var(--radius-pill);
  }
  .badge.admin {
    color: var(--accent);
    border-color: var(--accent);
    background: color-mix(in srgb, var(--accent) 12%, transparent);
  }
  .avbtns {
    display: flex;
    gap: var(--space-2);
    margin-top: var(--space-2);
    flex-wrap: wrap;
  }
  .avbtns .out {
    margin-left: auto;
    color: var(--danger);
  }
  .cards {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(300px, 440px));
    gap: var(--space-4);
    align-items: start;
  }
  .card {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
    background: var(--bg-elevated);
    box-shadow: var(--shadow-1);
  }
  .card h2 {
    margin: 0;
    font-size: var(--fs-base);
  }
  label {
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
  }
  .lbl {
    font-size: var(--fs-sm);
    color: var(--text-secondary);
  }
  .lfmstate.on {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    color: var(--success);
    margin: 0;
  }
</style>
