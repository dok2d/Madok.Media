<script lang="ts">
  import { push } from 'svelte-spa-router';
  import { login } from '../stores/auth';
  import { ApiError } from '../api/client';

  let username = '';
  let password = '';
  let error = '';
  let busy = false;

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
</style>
