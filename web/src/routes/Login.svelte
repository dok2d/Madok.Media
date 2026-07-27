<script lang="ts">
  import { push } from 'svelte-spa-router';
  import { login } from '../stores/auth';
  import { ApiError } from '../api/client';

  let username = '';
  let password = '';
  let error = '';
  let busy = false;

  // Android-клиентам — кнопка нативного приложения (если APK выложен).
  let apkAvailable = false;
  import { onMount as __apkOm } from 'svelte';
  import { get } from 'svelte/store';
  import { device } from '../stores/device';
  __apkOm(() => {
    // Android-клиенты и ТВ: у многих Android TV штатный браузер (Vewd)
    // не содержит "Android" в UA — ориентируемся на детектор устройства.
    if (!/android/i.test(navigator.userAgent) && get(device) !== 'tv') return;
    void fetch('/app/madok-media.apk', { method: 'HEAD' })
      .then((r) => (apkAvailable = r.ok))
      .catch(() => {});
  });

  async function submit(e: Event) {
    e.preventDefault();
    error = '';
    busy = true;
    try {
      await login(username, password);
      push('/music');
    } catch (err) {
      error = err instanceof ApiError ? err.message : 'Ошибка входа';
    } finally {
      busy = false;
    }
  }
</script>

<form class="card auth" on:submit={submit}>
  <h1>Вход</h1>
  {#if error}<p class="err" role="alert">{error}</p>{/if}
  <label>Имя пользователя<input bind:value={username} autocomplete="username" required /></label>
  <label>Пароль<input type="password" bind:value={password} autocomplete="current-password" required /></label
  >
  <button class="primary" type="submit" disabled={busy}>{busy ? '…' : 'Войти'}</button>
  {#if apkAvailable}
    <a class="apk" href="/app/madok-media.apk" download>Скачать приложение для Android</a>
  {/if}
  <p class="hint">Регистрация — только по инвайту.</p>
</form>

<style>
  .auth {
    width: 320px;
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
  }
  label {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    font-size: 0.85rem;
    color: var(--text-secondary);
  }
  .err {
    color: var(--danger);
  }
  .hint {
    color: var(--text-secondary);
    font-size: 0.8rem;
  }
  .apk {
    display: block;
    margin-top: 0.8rem;
    text-align: center;
    font-size: 0.9rem;
    color: var(--accent);
  }
</style>
