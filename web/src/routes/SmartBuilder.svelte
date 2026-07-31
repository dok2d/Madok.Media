<script lang="ts">
  import { push } from 'svelte-spa-router';
  import { api } from '../api/client';
  import type { Track } from '../api/types';
  import TrackList from '../lib/TrackList.svelte';
  import Icon from '../lib/Icon.svelte';

  // Field definitions: allowed operators and value kind.
  const FIELDS: Record<string, { label: string; ops: string[]; kind: 'num' | 'range' | 'bool' | 'list' }> = {
    genre: { label: 'Жанр', ops: ['in'], kind: 'list' },
    year: { label: 'Год', ops: ['between', 'gte', 'lte', 'eq'], kind: 'range' },
    bpm: { label: 'BPM', ops: ['between', 'gte', 'lte', 'eq'], kind: 'range' },
    danceability: { label: 'Танцевальность (0–3)', ops: ['between', 'gte', 'lte'], kind: 'range' },
    music_key: { label: 'Тональность', ops: ['in'], kind: 'list' },
    duration_seconds: { label: 'Длительность (с)', ops: ['between', 'gte', 'lte'], kind: 'range' },
    added_at: { label: 'Добавлено', ops: ['newer_than_days'], kind: 'num' },
    last_played_at: { label: 'Последнее прослушивание', ops: ['older_than_days'], kind: 'num' },
    is_favorite: { label: 'В избранном', ops: ['eq'], kind: 'bool' },
    play_count: { label: 'Прослушиваний', ops: ['gte', 'lte', 'eq'], kind: 'num' },
  };
  const OP_LABEL: Record<string, string> = {
    in: 'входит в',
    between: 'между',
    gte: '≥',
    lte: '≤',
    eq: '=',
    newer_than_days: 'новее (дней)',
    older_than_days: 'старше (дней)',
  };

  interface Cond {
    field: string;
    op: string;
    v: string;
    v2: string;
    b: boolean;
  }

  let name = '';
  let match: 'all' | 'any' = 'all';
  let conds: Cond[] = [{ field: 'genre', op: 'in', v: '', v2: '', b: true }];
  let sort = 'title';
  let order: 'asc' | 'desc' = 'asc';
  let limit = '';
  let preview: Track[] = [];
  let error = '';

  function addCond() {
    conds = [...conds, { field: 'bpm', op: 'between', v: '', v2: '', b: true }];
  }
  function removeCond(i: number) {
    conds = conds.filter((_, idx) => idx !== i);
  }
  function onFieldChange(c: Cond) {
    c.op = FIELDS[c.field].ops[0];
    conds = conds;
  }

  function buildRules() {
    const rules = conds.map((c) => {
      const def = FIELDS[c.field];
      let value: unknown;
      if (def.kind === 'list')
        value = c.v
          .split(',')
          .map((x) => x.trim())
          .filter(Boolean);
      else if (def.kind === 'bool') value = c.b;
      else if (c.op === 'between') value = [Number(c.v), Number(c.v2)];
      else value = Number(c.v);
      return { field: c.field, op: c.op, value };
    });
    const rs: Record<string, unknown> = { match, rules, sort, sort_order: order };
    if (limit.trim()) rs.limit = Number(limit);
    return rs;
  }

  async function runPreview() {
    error = '';
    try {
      const res = await api.post<{ tracks: Track[] }>('/playlists/preview', buildRules());
      preview = res.tracks ?? [];
    } catch (e) {
      error = (e as Error).message;
    }
  }

  async function save() {
    error = '';
    if (!name.trim()) {
      error = 'Укажите имя';
      return;
    }
    try {
      const res = await api.post<{ id: string }>('/playlists', {
        name: name.trim(),
        is_smart: true,
        rules: buildRules(),
      });
      push('/playlists/' + res.id);
    } catch (e) {
      error = (e as Error).message;
    }
  }
</script>

<h1><Icon name="sparkles" size={18} /> Smart-плейлист</h1>
{#if error}<p class="err">{error}</p>{/if}

<div class="card form">
  <input placeholder="Название" bind:value={name} />

  <div class="row">
    Совпадение:
    <select bind:value={match}>
      <option value="all">Все условия</option>
      <option value="any">Любое условие</option>
    </select>
  </div>

  {#each conds as c, i (i)}
    <div class="cond">
      <select bind:value={c.field} on:change={() => onFieldChange(c)}>
        {#each Object.entries(FIELDS) as [key, def]}<option value={key}>{def.label}</option>{/each}
      </select>
      <select bind:value={c.op}>
        {#each FIELDS[c.field].ops as op}<option value={op}>{OP_LABEL[op]}</option>{/each}
      </select>
      {#if FIELDS[c.field].kind === 'bool'}
        <label><input type="checkbox" bind:checked={c.b} /> да</label>
      {:else if FIELDS[c.field].kind === 'list'}
        <input placeholder={c.field === 'music_key' ? 'напр. C, A minor, F# major' : 'через запятую'} bind:value={c.v} />
      {:else if c.op === 'between'}
        <input type="number" step="any" placeholder="от" bind:value={c.v} />
        <input type="number" step="any" placeholder="до" bind:value={c.v2} />
      {:else}
        <input type="number" step="any" bind:value={c.v} />
      {/if}
      <button class="x" on:click={() => removeCond(i)} aria-label="Удалить"><Icon name="trash" size={16} /></button>
    </div>
  {/each}
  <button on:click={addCond}>+ Условие</button>

  <div class="row">
    Сортировка:
    <select bind:value={sort}>
      <option value="title">Название</option>
      <option value="year">Год</option>
      <option value="bpm">BPM</option>
      <option value="danceability">Танцевальность</option>
      <option value="recently_added">Недавно добавленные</option>
      <option value="most_played">Часто играемые</option>
      <option value="random">Случайно</option>
    </select>
    <select bind:value={order}><option value="asc">↑</option><option value="desc">↓</option></select>
    <input type="number" placeholder="лимит" bind:value={limit} style="width:6rem" />
  </div>

  <div class="row">
    <button on:click={runPreview}>Превью</button>
    <button class="primary" on:click={save}>Сохранить</button>
    <button on:click={() => push('/playlists')}>Отмена</button>
  </div>
</div>

{#if preview.length}
  <h2>Превью ({preview.length})</h2>
  <TrackList tracks={preview} />
{/if}

<style>
  .err {
    color: var(--danger);
  }
  .form {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    max-width: 820px;
  }
  .row {
    display: flex;
    gap: 0.5rem;
    align-items: center;
    flex-wrap: wrap;
  }
  .cond {
    display: flex;
    gap: 0.5rem;
    align-items: center;
    flex-wrap: wrap;
    background: var(--bg-secondary);
    border-radius: 6px;
    padding: 0.4rem 0.5rem;
  }
  .cond select,
  .cond input {
    min-width: 0;
  }
  .cond input[type='number'] {
    width: 7rem;
  }
  .x {
    border: none;
    background: none;
    color: var(--danger);
    cursor: pointer;
  }
</style>
