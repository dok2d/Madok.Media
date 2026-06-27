<script lang="ts">
  import { user } from '../stores/auth';
</script>

<h1>Админ-панель</h1>
{#if $user?.role !== 'admin'}
  <p class="err">Доступ только для администраторов.</p>
{:else}
  <p class="muted">Управление пользователями, инвайтами, failed-файлами — этап 15.</p>
{/if}

<style>
  .err {
    color: var(--danger);
  }
  .muted {
    color: var(--text-secondary);
  }
</style>
