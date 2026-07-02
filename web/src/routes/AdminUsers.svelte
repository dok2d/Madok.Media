<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import { confirmModal, alertModal } from '../lib/modal';
  import Crumbs from '../lib/Crumbs.svelte';
  import { user } from '../stores/auth';
  import type { User } from '../api/types';
  import Icon from '../lib/Icon.svelte';

  let users: User[] = [];
  let error = '';
  let nu = { username: '', password: '', role: 'user' };

  async function load() {
    try {
      users = (await api.get<{ users: User[] }>('/admin/users', { limit: 200 })).users ?? [];
    } catch (e) {
      error = (e as Error).message;
    }
  }
  // Surface failures instead of silently no-op'ing a role change / deactivate.
  async function guard(fn: () => Promise<void>) {
    error = '';
    try {
      await fn();
    } catch (e) {
      error = (e as Error).message;
      await alertModal('Не удалось: ' + (e as Error).message);
    }
  }
  async function create() {
    await guard(async () => {
      await api.post('/admin/users', nu);
      nu = { username: '', password: '', role: 'user' };
      await load();
    });
  }
  async function setRole(u: User, role: string) {
    await guard(async () => {
      await api.patch(`/admin/users/${u.id}`, { role });
      await load();
    });
  }
  function onRoleChange(u: User, e: Event) {
    void setRole(u, (e.currentTarget as HTMLSelectElement).value);
  }
  async function toggleActive(u: User) {
    await guard(async () => {
      await api.patch(`/admin/users/${u.id}`, { active: !u.is_active });
      await load();
    });
  }
  async function remove(u: User) {
    if (await confirmModal(`Удалить ${u.username}?`, { ok: 'Удалить', danger: true })) {
      await guard(async () => {
        await api.del(`/admin/users/${u.id}`);
        await load();
      });
    }
  }
  async function resetPw(u: User) {
    await guard(async () => {
      const r = await api.post<{ new_password: string }>(`/admin/users/${u.id}/reset-password`);
      await alertModal(`Новый пароль для ${u.username}: ${r.new_password}`);
    });
  }
  onMount(load);
</script>

<Crumbs items={[{ title: 'Админка', href: '#/admin' }]} current="Пользователи" />
<h1>Пользователи</h1>
<nav class="subtabs">
  <a class="on" href="#/admin/users">Учётные записи</a>
  <a href="#/admin/invites">Инвайты</a>
</nav>
<p class="muted subtitle">Учётные записи, роли и доступ к серверу.</p>
{#if error}<p class="err">{error}</p>{/if}

<form class="new card" on:submit|preventDefault={create}>
  <input placeholder="username" bind:value={nu.username} required />
  <input placeholder="пароль (≥8)" bind:value={nu.password} required />
  <select bind:value={nu.role}><option value="user">user</option><option value="admin">admin</option></select>
  <button class="primary" type="submit">Создать</button>
</form>

<div class="table-wrap">
  <table>
    <thead><tr><th>Имя</th><th>Роль</th><th>Активен</th><th></th></tr></thead>
    <tbody>
      {#each users as u (u.id)}
        {@const self = u.id === $user?.id}
        <tr>
          <td>{u.username}{#if self} <span class="me">(вы)</span>{/if}</td>
          <td>
            {#if self}
              <span class="badge {u.role === 'admin' ? 'accent' : ''}">{u.role}</span>
            {:else}
              <select value={u.role} on:change={(e) => onRoleChange(u, e)}>
                <option value="user">user</option><option value="admin">admin</option>
              </select>
            {/if}
          </td>
          <td>
            {#if self}<span class="badge accent">да</span>{:else}<button on:click={() => toggleActive(u)}
                >{u.is_active ? 'да' : 'нет'}</button
              >{/if}
          </td>
          <td class="actions">
            <button on:click={() => resetPw(u)}>Сброс пароля</button>
            {#if !self}<button class="danger" on:click={() => remove(u)}>Удалить</button>{/if}
          </td>
        </tr>
      {/each}
    </tbody>
  </table>
</div>

{#if users.length === 0 && !error}
  <p class="muted empty">Пользователей нет.</p>
{/if}

<style>
  h1 {
    margin-bottom: var(--space-1);
  }
  .subtitle {
    margin: 0 0 var(--space-4);
    font-size: var(--fs-sm);
  }
  .new {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
    margin: 0 0 var(--space-4);
  }
  .table-wrap {
    overflow-x: auto;
  }
  table {
    width: 100%;
    border-collapse: collapse;
  }
  th,
  td {
    padding: 0.5rem 0.6rem;
    border-bottom: 1px solid var(--border);
    text-align: left;
  }
  thead th {
    color: var(--text-secondary);
    font-size: var(--fs-xs);
    font-weight: var(--weight-semibold);
    text-transform: uppercase;
    letter-spacing: 0.04em;
  }
  tbody tr:hover {
    background: var(--bg-secondary);
  }
  .actions {
    white-space: nowrap;
  }
  .actions button {
    margin-right: var(--space-1);
  }
  .badge {
    display: inline-block;
    padding: 0.1rem 0.5rem;
    border-radius: var(--radius-pill);
    font-size: var(--fs-xs);
    background: color-mix(in srgb, var(--text-secondary) 15%, transparent);
    color: var(--text-secondary);
  }
  .badge.accent {
    background: color-mix(in srgb, var(--accent) 15%, transparent);
    color: var(--accent);
  }
  .danger {
    color: var(--danger);
  }
  .me {
    color: var(--text-secondary);
    font-size: var(--fs-xs);
  }
  .empty {
    text-align: center;
    padding: var(--space-6) 0;
  }
  .subtabs {
    display: flex;
    gap: var(--space-2);
    margin: var(--space-2) 0 var(--space-4);
  }
  .subtabs a {
    padding: var(--space-1) var(--space-3);
    border: 1px solid var(--border);
    border-radius: var(--radius-pill);
    font-size: var(--fs-sm);
    background: var(--bg-secondary);
    text-decoration: none;
    color: var(--text-primary);
  }
  .subtabs a.on {
    background: var(--accent);
    color: var(--accent-text);
    border-color: var(--accent);
  }
  .subtabs a:hover:not(.on) {
    border-color: var(--accent);
    color: var(--accent);
  }
</style>
