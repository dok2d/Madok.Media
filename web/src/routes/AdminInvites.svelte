<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import { copyText } from '../lib/clipboard';
  import Crumbs from '../lib/Crumbs.svelte';
  import { confirmModal } from '../lib/modal';
  import Icon from '../lib/Icon.svelte';

  interface Invite {
    id: string;
    code: string;
    status: string;
    expires_at: string;
    used_by?: string;
  }
  let invites: Invite[] = [];
  let filter = 'active';
  let error = '';
  let lastLink = '';

  async function load() {
    try {
      invites = (await api.get<{ invites: Invite[] }>('/admin/invites', { status: filter })).invites ?? [];
    } catch (e) {
      error = (e as Error).message;
    }
  }
  async function create() {
    try {
      const r = await api.post<{ code: string }>('/admin/invites');
      lastLink = `${window.location.origin}/#/register?invite=${r.code}`;
      await load();
    } catch (e) {
      error = (e as Error).message;
    }
  }
  async function revoke(id: string) {
    if (!(await confirmModal('Отозвать инвайт? Ссылка перестанет работать.', { ok: 'Отозвать', danger: true })))
      return;
    try {
      await api.del(`/admin/invites/${id}`);
      await load();
    } catch (e) {
      error = (e as Error).message;
    }
  }
  let copiedKey = '';
  async function copy(text: string, key = '') {
    copiedKey = (await copyText(text)) ? key || text : '';
    setTimeout(() => (copiedKey = ''), 2000);
  }
  // The reactive statement already runs once at init — onMount(load) doubled it.
  $: filter, load();
</script>

<Crumbs
  items={[
    { title: 'Админка', href: '#/admin' },
    { title: 'Пользователи', href: '#/admin/users' },
  ]}
  current="Инвайты"
/>
<h1>Инвайты</h1>
<nav class="subtabs">
  <a href="#/admin/users">Учётные записи</a>
  <a class="on" href="#/admin/invites">Инвайты</a>
</nav>
<p class="muted subtitle">Инвайт-ссылки для регистрации новых пользователей.</p>
{#if error}<p class="err">{error}</p>{/if}

<div class="bar card">
  <button class="primary" on:click={create}>Создать инвайт</button>
  <select bind:value={filter}>
    <option value="active">Активные</option>
    <option value="used">Использованные</option>
    <option value="expired">Истёкшие</option>
    <option value="all">Все</option>
  </select>
</div>

{#if lastLink}
  <p class="link">
    Ссылка: <code>{lastLink}</code>
    <button on:click={() => copy(lastLink, 'link')}>{copiedKey === 'link' ? 'Скопировано ✓' : 'Копировать'}</button>
  </p>
{/if}

<div class="table-wrap">
  <table>
    <thead><tr><th>Код</th><th>Статус</th><th>Истекает</th><th></th></tr></thead>
    <tbody>
      {#each invites as inv (inv.id)}
        <tr>
          <td>
            <code>{inv.code.slice(0, 12)}…</code>
            <button on:click={() => copy(inv.code)} title="Скопировать код">
              {copiedKey === inv.code ? '✓' : '⧉'}
            </button>
          </td>
          <td>
            <span
              class="badge {inv.status === 'active' ? 'accent' : ''} {inv.status === 'expired' ? 'danger' : ''}"
              >{inv.status}</span
            >
          </td>
          <td class="muted">{new Date(inv.expires_at).toLocaleString()}</td>
          <td
            >{#if inv.status === 'active'}<button class="danger" on:click={() => revoke(inv.id)}
                >Отозвать</button
              >{/if}</td
          >
        </tr>
      {/each}
    </tbody>
  </table>
</div>

{#if invites.length === 0 && !error}
  <p class="muted empty">Инвайтов нет.</p>
{/if}

<style>
  h1 {
    margin-bottom: var(--space-1);
  }
  .subtitle {
    margin: 0 0 var(--space-4);
    font-size: var(--fs-sm);
  }
  .bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
    margin: 0 0 var(--space-4);
  }
  .link {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
    margin: 0 0 var(--space-4);
  }
  .link code {
    background: var(--bg-secondary);
    padding: 0.1rem 0.3rem;
    border-radius: var(--radius-xs);
    word-break: break-all;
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
  .badge.danger {
    background: color-mix(in srgb, var(--danger) 15%, transparent);
    color: var(--danger);
  }
  .danger {
    color: var(--danger);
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
