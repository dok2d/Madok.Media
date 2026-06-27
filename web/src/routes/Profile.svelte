<script lang="ts">
  import { user, logout } from '../stores/auth';
  import { theme, setTheme, type Theme } from '../stores/theme';

  const themes: Theme[] = ['light', 'dark', 'system'];

  function onThemeChange(e: Event) {
    setTheme((e.target as HTMLSelectElement).value as Theme);
  }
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
