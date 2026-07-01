<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { Section } from '../api/types';
  import { confirmModal, alertModal } from '../lib/modal';
  import Crumbs from '../lib/Crumbs.svelte';
  import Icon from '../lib/Icon.svelte';

  let sections: Section[] = [];
  let error = '';

  // Editing buffer for create/update. id === '' means "new".
  const blank = (): Partial<Section> => ({
    id: '',
    name: '',
    domain: 'video',
    parser: 'movie',
    display_type: 'grid',
    content_type: 'generic',
    auto_advance: false,
    shuffle: false,
    show_on_home: true, // new sections appear on their domain home by default (opt-out)
    position: 0,
  });
  let form: Partial<Section> = blank();
  let editingId = '';

  const displayLabels: Record<string, string> = {
    grid: 'Сетка (постеры)',
    tiles: 'Плитка (превью 16:9)',
    table_preview: 'Таблица с превью',
    list: 'Список',
  };
  const parserLabels: Record<string, string> = {
    movie: 'Фильмы (папка = название (год))',
    series: 'Сериалы (Сериал/Сезон/Серия)',
    channel: 'Каналы (папка = канал)',
    flat: 'Простой (каждый файл — элемент)',
  };
  const contentLabels: Record<string, string> = {
    generic: 'Обычный (треки)',
    clips: 'Клипы (видео)',
  };

  async function load() {
    error = '';
    try {
      const [v, m] = await Promise.all([
        api.get<{ data: Section[] }>('/sections', { domain: 'video' }),
        api.get<{ data: Section[] }>('/sections', { domain: 'music' }),
      ]);
      sections = [...(v.data ?? []), ...(m.data ?? [])];
    } catch (e) {
      error = (e as Error).message;
    }
  }

  function startNew() {
    form = blank();
    editingId = 'new';
  }
  function startEdit(s: Section) {
    form = { ...s };
    editingId = s.id;
  }
  function cancel() {
    editingId = '';
    form = blank();
  }

  async function save() {
    if (!form.name?.trim()) {
      await alertModal('Укажите название раздела.');
      return;
    }
    const body = {
      name: form.name,
      domain: form.domain,
      parser: form.parser,
      display_type: form.display_type,
      content_type: form.content_type,
      auto_advance: form.auto_advance,
      shuffle: form.shuffle,
      show_on_home: form.show_on_home,
      position: form.position ?? 0,
    };
    try {
      if (form.id) {
        await api.put('/admin/sections/' + form.id, body);
      } else {
        await api.post('/admin/sections', body);
      }
      cancel();
      await load();
    } catch (e) {
      error = (e as Error).message;
    }
  }

  async function remove(s: Section) {
    if (!(await confirmModal(`Удалить раздел «${s.name}»?`, { ok: 'Удалить', danger: true }))) return;
    try {
      await api.del('/admin/sections/' + s.id);
      await load();
    } catch (e) {
      error = (e as Error).message;
    }
  }

  onMount(load);
</script>

<h1>Разделы</h1>
<Crumbs items={[{ title: 'Админка', href: '#/admin' }]} current="Разделы" />
<p class="muted">
  Разделы группируют контент в МУЗЫКЕ и ВИДЕО. Папки назначаются разделам в
  <a href="#/admin/scanner">Сканере</a> (древо). Разделы с включённой отметкой «Показывать на
  главной» выводятся рядом на главной своего домена. Любой раздел можно удалить.
</p>

{#if error}<p class="err">{error}</p>{/if}

<button class="primary" on:click={startNew} disabled={editingId === 'new'}>+ Новый раздел</button>

{#if editingId}
  <div class="card editor">
    <h2>{form.id ? 'Редактирование раздела' : 'Новый раздел'}</h2>
    <label>Название<input bind:value={form.name} /></label>
    <label>
      Область
      <select bind:value={form.domain} disabled={!!form.id}>
        <option value="video">Видео</option>
        <option value="music">Музыка</option>
      </select>
    </label>
    {#if form.domain === 'video'}
      <label>
        Метод парсинга
        <select bind:value={form.parser}>
          {#each Object.entries(parserLabels) as [v, l]}<option value={v}>{l}</option>{/each}
        </select>
      </label>
    {:else}
      <label>
        Тип контента
        <select bind:value={form.content_type}>
          {#each Object.entries(contentLabels) as [v, l]}<option value={v}>{l}</option>{/each}
        </select>
      </label>
      {#if form.content_type !== 'clips'}
        <label class="check">
          <input
            type="checkbox"
            checked={form.parser === 'channel'}
            on:change={(e) => (form.parser = e.currentTarget.checked ? 'channel' : 'flat')}
          />
          Группировать по папкам (как «Каналы» у видео — например, отдельные подкасты)
        </label>
      {/if}
    {/if}
    <label>
      Тип отображения
      <select bind:value={form.display_type}>
        {#each Object.entries(displayLabels) as [v, l]}<option value={v}>{l}</option>{/each}
      </select>
    </label>
    <label class="check"><input type="checkbox" bind:checked={form.auto_advance} /> Автоматическое переключение</label>
    {#if form.auto_advance}
      <label class="check"><input type="checkbox" bind:checked={form.shuffle} /> В случайном порядке</label>
    {/if}
    <label class="check">
      <input type="checkbox" bind:checked={form.show_on_home} /> Показывать рядом на главной ({form.domain ===
      'music'
        ? 'Музыка'
        : 'Видео'})
    </label>
    <label>Позиция<input type="number" bind:value={form.position} /></label>
    <div class="row">
      <button class="primary" on:click={save}>Сохранить</button>
      <button on:click={cancel}>Отмена</button>
    </div>
  </div>
{/if}

<div class="tablewrap">
  <table>
    <thead>
      <tr><th>Название</th><th>Область</th><th>Отображение</th><th>Контент</th><th>Автопереход</th><th>Элементов</th><th></th></tr>
    </thead>
    <tbody>
      {#each sections as s (s.id)}
        <tr>
          <td class="name">{s.name}</td>
          <td><span class="pill">{s.domain === 'music' ? 'Музыка' : 'Видео'}</span></td>
          <td><span class="pill">{displayLabels[s.display_type] ?? s.display_type}</span></td>
          <td>{s.domain === 'video' ? (parserLabels[s.parser ?? 'movie'] ?? s.parser) : (contentLabels[s.content_type] ?? s.content_type)}</td>
          <td>{s.auto_advance ? (s.shuffle ? 'да (случайно)' : 'да') : '—'}</td>
          <td>{s.item_count}</td>
          <td class="actions">
            <button on:click={() => startEdit(s)}>Изм.</button>
            <button class="danger" on:click={() => remove(s)}>Удалить</button>
          </td>
        </tr>
      {:else}
        <tr><td colspan="7"><p class="muted empty">Разделов пока нет.</p></td></tr>
      {/each}
    </tbody>
  </table>
</div>

<style>
  p.muted {
    max-width: 720px;
  }
  .editor {
    max-width: 480px;
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
    margin: var(--space-4) 0;
  }
  .editor h2 {
    margin: 0 0 var(--space-1);
  }
  .editor label {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
    font-size: var(--fs-sm);
    color: var(--text-secondary);
  }
  .editor label.check {
    flex-direction: row;
    align-items: center;
    gap: var(--space-2);
    color: var(--text-primary);
  }
  .row {
    display: flex;
    gap: var(--space-2);
    margin-top: var(--space-1);
  }
  .tablewrap {
    margin-top: var(--space-4);
    overflow-x: auto;
  }
  table {
    width: 100%;
    border-collapse: collapse;
  }
  th,
  td {
    padding: var(--space-2) var(--space-3);
    border-bottom: 1px solid var(--border);
    text-align: left;
    font-size: var(--fs-sm);
  }
  th {
    font-size: var(--fs-xs);
    font-weight: var(--weight-semibold);
    color: var(--text-secondary);
    text-transform: uppercase;
    letter-spacing: 0.04em;
    white-space: nowrap;
  }
  tbody tr:hover {
    background: var(--bg-secondary);
  }
  .name {
    font-weight: var(--weight-semibold);
  }
  .pill {
    display: inline-block;
    padding: 0 var(--space-2);
    border: 1px solid var(--border);
    border-radius: var(--radius-pill);
    font-size: var(--fs-xs);
    line-height: 1.6;
    color: var(--text-secondary);
    white-space: nowrap;
  }
  .actions {
    display: flex;
    gap: var(--space-1);
    justify-content: flex-end;
  }
  .danger {
    color: var(--danger);
  }
  .empty {
    text-align: center;
    margin: var(--space-5) 0;
  }
</style>
