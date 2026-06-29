<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import { confirmModal, alertModal } from '../lib/modal';
  import type { User } from '../api/types';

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
  async function create() {
    await api.post('/admin/users', nu);
    nu = { username: '', password: '', role: 'user' };
    await load();
  }
  async function setRole(u: User, role: string) {
    await api.patch(`/admin/users/${u.id}`, { role });
    await load();
  }
  function onRoleChange(u: User, e: Event) {
    void setRole(u, (e.currentTarget as HTMLSelectElement).value);
  }
  async function toggleActive(u: User) {
    await api.patch(`/admin/users/${u.id}`, { active: !u.is_active });
    await load();
  }
  async function remove(u: User) {
    if (await confirmModal(`Удалить ${u.username}?`, { ok: 'Удалить', danger: true })) {
      await api.del(`/admin/users/${u.id}`);
      await load();
    }
  }
  async function resetPw(u: User) {
    const r = await api.post<{ new_password: string }>(`/admin/users/${u.id}/reset-password`);
    await alertModal(`Новый пароль для ${u.username}: ${r.new_password}`);
  }
  onMount(load);
</script>

<h1>Пользователи</h1>
<p><a href="#/admin">← Дашборд</a></p>
{#if error}<p class="err">{error}</p>{/if}

<form class="new" on:submit|preventDefault={create}>
  <input placeholder="username" bind:value={nu.username} required />
  <input placeholder="пароль (≥12)" bind:value={nu.password} required />
  <select bind:value={nu.role}><option value="user">user</option><option value="admin">admin</option></select>
  <button class="primary" type="submit">Создать</button>
</form>

<table>
  <thead><tr><th>Имя</th><th>Роль</th><th>Активен</th><th></th></tr></thead>
  <tbody>
    {#each users as u (u.id)}
      <tr>
        <td>{u.username}</td>
        <td>
          <select value={u.role} on:change={(e) => onRoleChange(u, e)}>
            <option value="user">user</option><option value="admin">admin</option>
          </select>
        </td>
        <td><button on:click={() => toggleActive(u)}>{u.is_active ? 'да' : 'нет'}</button></td>
        <td>
          <button on:click={() => resetPw(u)}>Сброс пароля</button>
          <button class="danger" on:click={() => remove(u)}>Удалить</button>
        </td>
      </tr>
    {/each}
  </tbody>
</table>

<style>
  .err {
    color: var(--danger);
  }
  .new {
    display: flex;
    gap: 0.5rem;
    margin: 1rem 0;
  }
  table {
    width: 100%;
    border-collapse: collapse;
  }
  th,
  td {
    padding: 0.4rem 0.5rem;
    border-bottom: 1px solid var(--border);
    text-align: left;
  }
  .danger {
    color: var(--danger);
  }
</style>
