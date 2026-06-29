<script lang="ts">
  import { onMount } from 'svelte';
  import { user, logout } from '../stores/auth';
  import { theme, setTheme, type Theme } from '../stores/theme';
  import { api } from '../api/client';

  const themes: Theme[] = ['light', 'dark', 'system'];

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
  <p><strong>Пользователь:</strong> {$user?.username}</p>
  <p><strong>Роль:</strong> {$user?.role}</p>

  <label>
    Тема
    <select value={$theme} on:change={onThemeChange}>
      {#each themes as t}<option value={t}>{t}</option>{/each}
    </select>
  </label>

  <button on:click={logout}>Выйти</button>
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
</style>
