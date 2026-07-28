<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { RadioStation } from '../api/types';
  import { engine } from '../audio/engine';
  import { user } from '../stores/auth';
  import { player } from '../stores/player';
  import { confirmModal } from './modal';
  import EditModal from './EditModal.svelte';
  import Icon from './Icon.svelte';

  let stations: RadioStation[] = [];
  let adding = false;
  let name = '';
  let url = '';
  let error = '';
  let filter = '';

  $: isAdmin = $user?.role === 'admin';
  $: nowUrl = $player.radio?.url ?? '';
  $: shown = filter.trim()
    ? stations.filter((s) => s.name.toLowerCase().includes(filter.trim().toLowerCase()))
    : stations;

  // Стабильный «фирменный» градиент станции из её имени: у станций нет
  // логотипов, а одинаковые серые плитки неразличимы боковым зрением.
  function hue(s: string): number {
    let h = 0;
    for (let i = 0; i < s.length; i++) h = (h * 31 + s.charCodeAt(i)) % 360;
    return h;
  }
  function host(u: string): string {
    try {
      return new URL(u).hostname.replace(/^www\./, '');
    } catch {
      return '';
    }
  }

  async function load() {
    try {
      stations = (await api.get<{ data: RadioStation[] }>('/radio')).data ?? [];
    } catch {
      stations = [];
    }
  }

  async function add() {
    error = '';
    if (!name.trim() || !url.trim()) {
      error = 'Укажите название и URL потока.';
      return;
    }
    try {
      await api.post('/radio', { name: name.trim(), stream_url: url.trim() });
      name = '';
      url = '';
      adding = false;
      await load();
    } catch (e) {
      error = (e as Error).message;
    }
  }

  async function remove(st: RadioStation) {
    if (!(await confirmModal(`Удалить станцию «${st.name}» из общего списка?`, { ok: 'Удалить', danger: true })))
      return;
    await api.del('/admin/radio/' + st.id);
    await load();
  }

  async function toggleFavorite(st: RadioStation) {
    try {
      if (st.favorite) await api.del(`/radio/${st.id}/favorite`);
      else await api.post(`/radio/${st.id}/favorite`);
      await load(); // backend re-sorts favorites first
    } catch {
      /* ignore */
    }
  }

  let editing: RadioStation | null = null;
  async function saveEdit(e: CustomEvent<Record<string, string | number>>) {
    if (!editing) return;
    const v = e.detail;
    try {
      await api.put(`/admin/radio/${editing.id}`, {
        name: String(v.name ?? ''),
        stream_url: String(v.stream_url ?? ''),
      });
      editing = null;
      await load();
    } catch (err) {
      error = (err as Error).message;
    }
  }

  onMount(load);
</script>

<section class="section">
  <div class="head">
    <h2>Радио</h2>
    {#if stations.length > 8}
      <input class="filter" placeholder="Найти станцию…" bind:value={filter} />
    {/if}
    {#if isAdmin}
      <button class="link" on:click={() => (adding = !adding)}>{adding ? 'Отмена' : '+ Добавить станцию'}</button>
    {/if}
  </div>

  {#if adding && isAdmin}
    <div class="addform">
      <input placeholder="Название" bind:value={name} />
      <input placeholder="URL потока (http/https)" bind:value={url} />
      <button class="primary" on:click={add}>Добавить</button>
    </div>
    {#if error}<p class="err">{error}</p>{/if}
  {/if}

  {#if shown.length}
    <div class="list">
      {#each shown as st (st.id)}
        {@const playing = nowUrl === st.stream_url}
        <div class="card" class:playing>
          <button class="body" on:click={() => engine.playRadio(st.id, st.name, st.stream_url)}>
            <span class="logo" style="--h: {hue(st.name)}">
              {#if playing}
                <span class="eq"><i /><i /><i /></span>
              {:else}
                {st.name.trim().charAt(0).toUpperCase()}
              {/if}
            </span>
            <span class="meta">
              <span class="nm">{st.name}</span>
              <span class="sub">{playing ? 'В эфире' : host(st.stream_url)}</span>
            </span>
          </button>
          <span class="actions">
            <button
              class="act star"
              class:on={st.favorite}
              title={st.favorite ? 'Убрать из избранного' : 'В избранное'}
              on:click={() => toggleFavorite(st)}><Icon name="star" size={15} /></button
            >
            {#if isAdmin}
              <button class="act" title="Редактировать" on:click={() => (editing = st)}><Icon name="edit" size={14} /></button>
              <button class="act danger" title="Удалить" on:click={() => remove(st)}><Icon name="trash" size={14} /></button>
            {/if}
          </span>
        </div>
      {/each}
    </div>
  {:else if stations.length}
    <p class="muted">Ничего не найдено.</p>
  {:else}
    <p class="muted">Станций пока нет.</p>
  {/if}
</section>

{#if editing}
  <EditModal
    title="Редактирование станции"
    fields={[
      { key: 'name', label: 'Название', value: editing.name },
      { key: 'stream_url', label: 'URL потока (http/https)', value: editing.stream_url },
    ]}
    on:save={saveEdit}
    on:close={() => (editing = null)}
  />
{/if}

<style>
  .section {
    margin-bottom: 1.5rem;
  }
  .head {
    display: flex;
    align-items: center;
    gap: 1rem;
    margin: 0 0 0.7rem;
  }
  .head h2 {
    margin: 0;
  }
  .filter {
    flex: 0 1 220px;
    min-width: 120px;
    padding: 0.35rem 0.65rem;
    border-radius: var(--radius-m, 8px);
  }
  .link {
    border: none;
    background: none;
    color: var(--accent);
    cursor: pointer;
    margin-left: auto;
  }
  .addform {
    display: flex;
    gap: 0.5rem;
    flex-wrap: wrap;
    margin-bottom: 0.6rem;
  }
  .addform input {
    flex: 1;
    min-width: 160px;
  }
  .list {
    display: flex;
    flex-direction: column;
    gap: 0.45rem;
  }
  .card {
    position: relative;
    display: flex;
    align-items: center;
    background: var(--bg-secondary);
    border-radius: var(--radius-l, 12px);
    box-shadow: var(--shadow-1, 0 1px 3px rgba(0, 0, 0, 0.2));
    transition:
      transform 0.12s ease,
      box-shadow 0.12s ease;
    overflow: hidden;
  }
  .card:hover {
    transform: translateY(-1px);
    box-shadow: var(--shadow-2, 0 4px 10px rgba(0, 0, 0, 0.25));
  }
  /* Играющая станция — заметно крупнее остальных. */
  .card.playing {
    outline: 2px solid var(--accent);
    box-shadow: var(--shadow-2, 0 4px 10px rgba(0, 0, 0, 0.25));
  }
  .card.playing .body {
    padding: 0.95rem 1rem;
    gap: 0.9rem;
  }
  .card.playing .logo {
    width: 58px;
    height: 58px;
    font-size: 1.4rem;
  }
  .card.playing .nm {
    font-size: 1.15rem;
  }
  .card.playing .sub {
    font-size: 0.85rem;
  }
  .card.playing .eq {
    height: 24px;
  }
  .card.playing .eq i {
    width: 5px;
  }
  .body {
    flex: 1;
    display: flex;
    align-items: center;
    gap: 0.7rem;
    padding: 0.6rem 0.7rem;
    background: none;
    border: none;
    color: var(--text-primary);
    cursor: pointer;
    text-align: left;
    min-width: 0;
  }
  .logo {
    flex: none;
    width: 42px;
    height: 42px;
    border-radius: 50%;
    display: grid;
    place-items: center;
    font-weight: 700;
    font-size: 1.1rem;
    color: #fff;
    background: linear-gradient(135deg, hsl(var(--h), 62%, 46%), hsl(calc(var(--h) + 45), 62%, 34%));
  }
  .meta {
    display: flex;
    flex-direction: column;
    min-width: 0;
    gap: 0.1rem;
  }
  .nm {
    /* Строка на всю ширину — имя не обрезаем, длинное переносится. */
    white-space: normal;
    overflow-wrap: anywhere;
    font-weight: 600;
  }
  .sub {
    font-size: 0.75rem;
    color: var(--text-secondary);
    overflow-wrap: anywhere;
  }
  .playing .sub {
    color: var(--accent);
  }
  /* Эквалайзер играющей станции */
  .eq {
    display: flex;
    align-items: flex-end;
    gap: 3px;
    height: 18px;
  }
  .eq i {
    width: 4px;
    border-radius: 2px;
    background: #fff;
    animation: eq 0.9s ease-in-out infinite;
  }
  .eq i:nth-child(1) {
    animation-delay: 0s;
  }
  .eq i:nth-child(2) {
    animation-delay: 0.25s;
  }
  .eq i:nth-child(3) {
    animation-delay: 0.5s;
  }
  @keyframes eq {
    0%,
    100% {
      height: 5px;
    }
    50% {
      height: 17px;
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .eq i {
      animation: none;
      height: 11px;
    }
  }
  .actions {
    display: flex;
    align-items: center;
    padding-right: 0.3rem;
  }
  .act {
    border: none;
    background: none;
    color: var(--text-secondary);
    cursor: pointer;
    padding: 0.45rem 0.35rem;
    border-radius: var(--radius-s, 6px);
  }
  .act:hover {
    color: var(--text-primary);
    background: var(--overlay, rgba(255, 255, 255, 0.06));
  }
  .act.danger:hover {
    color: var(--danger);
  }
  .star.on {
    color: var(--warning);
  }
  .star.on :global(svg) {
    fill: currentColor;
  }
  .star:hover {
    color: var(--warning);
  }
</style>
