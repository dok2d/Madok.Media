<script lang="ts">
  import { push, querystring } from 'svelte-spa-router';
  import { register } from '../stores/auth';
  import { ApiError } from '../api/client';

  let inviteCode = new URLSearchParams($querystring).get('invite') ?? '';
  let username = '';
  let password = '';
  let error = '';
  let busy = false;

  async function submit(e: Event) {
    e.preventDefault();
    error = '';
    busy = true;
    try {
      await register(inviteCode, username, password);
      push('/music');
    } catch (err) {
      error = err instanceof ApiError ? err.message : 'Ошибка регистрации';
    } finally {
      busy = false;
    }
  }
</script>

<form class="card auth" on:submit={submit}>
  <h1>Регистрация</h1>
  {#if error}<p class="err" role="alert">{error}</p>{/if}
  <label>Код приглашения<input bind:value={inviteCode} required /></label>
  <label>Имя пользователя (3–32)<input bind:value={username} required /></label>
  <label>Пароль (≥ 12 символов)<input type="password" bind:value={password} required /></label>
  <button class="primary" type="submit" disabled={busy}>{busy ? '…' : 'Создать аккаунт'}</button>
  <a href="#/login">Уже есть аккаунт? Войти</a>
</form>

<style>
  .auth {
    width: 340px;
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
</style>
