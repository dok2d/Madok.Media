<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import { copyText } from '../lib/clipboard';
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

<h1>Инвайты</h1>
<p><a href="#/admin"><Icon name="arrow-left" size={14} /> Дашборд</a></p>
{#if error}<p class="err">{error}</p>{/if}

<div class="bar">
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
        <td>{inv.status}</td>
        <td>{new Date(inv.expires_at).toLocaleString()}</td>
        <td
          >{#if inv.status === 'active'}<button class="danger" on:click={() => revoke(inv.id)}
              >Отозвать</button
            >{/if}</td
        >
      </tr>
    {/each}
  </tbody>
</table>

<style>
  .err {
    color: var(--danger);
  }
  .bar {
    display: flex;
    gap: 0.5rem;
    margin: 1rem 0;
  }
  .link code {
    background: var(--bg-secondary);
    padding: 0.1rem 0.3rem;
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
