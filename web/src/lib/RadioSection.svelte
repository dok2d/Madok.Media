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

  $: isAdmin = $user?.role === 'admin';
  $: nowUrl = $player.radio?.url ?? '';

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

  {#if stations.length}
    <div class="grid">
      {#each stations as st (st.id)}
        <div class="station" class:playing={nowUrl === st.stream_url}>
          <button class="play" on:click={() => engine.playRadio(st.id, st.name, st.stream_url)}>
            <span class="ico"><Icon name={nowUrl === st.stream_url ? 'play' : 'radio'} size={16} /></span>
            <span class="nm">{st.name}</span>
          </button>
          <button
            class="del star"
            class:on={st.favorite}
            title={st.favorite ? 'Убрать из избранного' : 'В избранное'}
            on:click={() => toggleFavorite(st)}><Icon name="star" size={15} /></button
          >
          {#if isAdmin}
            <button class="del" title="Редактировать" on:click={() => (editing = st)}><Icon name="edit" size={15} /></button>
            <button class="del" title="Удалить" on:click={() => remove(st)}><Icon name="trash" size={15} /></button>
          {/if}
        </div>
      {/each}
    </div>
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
    margin: 0 0 0.6rem;
  }
  .head h2 {
    margin: 0;
  }
  .link {
    border: none;
    background: none;
    color: var(--accent);
    cursor: pointer;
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
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(200px, 1fr));
    gap: 0.6rem;
  }
  .station {
    display: flex;
    align-items: center;
    background: var(--bg-secondary);
    border-radius: 8px;
    overflow: hidden;
  }
  .station.playing {
    outline: 2px solid var(--accent);
  }
  .play {
    flex: 1;
    display: flex;
    align-items: center;
    gap: 0.5rem;
    padding: 0.6rem 0.7rem;
    background: none;
    border: none;
    color: var(--text-primary);
    cursor: pointer;
    text-align: left;
    min-width: 0;
  }
  .nm {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .del {
    border: none;
    background: none;
    color: var(--text-secondary);
    cursor: pointer;
    padding: 0.6rem;
  }
  .del:hover {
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
