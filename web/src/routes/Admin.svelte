<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';

  interface Dash {
    users: number;
    active_users_week: number;
    tracks: number;
    videos: number;
    video_groups: number;
    failed_files: number;
    pending_scrobbles: number;
    unidentified: number;
  }
  let d: Dash | null = null;
  let error = '';
  onMount(async () => {
    try {
      d = await api.get<Dash>('/admin/dashboard');
    } catch (e) {
      error = (e as Error).message;
    }
  });

  // Grouped stats table; `warn` rows highlight non-zero values (they mean
  // "needs attention"), `href` links straight to where the number is handled.
  interface StatRow {
    key: keyof Dash;
    label: string;
    hint?: string;
    href?: string;
    warn?: boolean;
  }
  const statGroups: { title: string; rows: StatRow[] }[] = [
    {
      title: 'Пользователи',
      rows: [
        { key: 'users', label: 'Всего', href: '#/admin/users' },
        { key: 'active_users_week', label: 'Активных за неделю', hint: 'Слушали или смотрели что-то за последние 7 дней' },
      ],
    },
    {
      title: 'Каталог',
      rows: [
        { key: 'tracks', label: 'Треков' },
        { key: 'videos', label: 'Видео' },
        { key: 'video_groups', label: 'Видео-групп', hint: 'Сериалы, подкасты и прочие контейнеры' },
      ],
    },
    {
      title: 'Требует внимания',
      rows: [
        { key: 'failed_files', label: 'Файлы с ошибками', hint: 'Не удалось обработать при сканировании', href: '#/admin/scanner', warn: true },
        { key: 'unidentified', label: 'Не опознано', hint: 'Треки без исполнителя/альбома или с заглушками «(Unknown …)»', href: '#/admin/unidentified', warn: true },
        { key: 'pending_scrobbles', label: 'Скробблы в очереди', hint: 'Ждут отправки в Last.fm', warn: true },
      ],
    },
  ];
  const fmtNum = (n: number) => n.toLocaleString('ru-RU');


</script>

<h1>Админ-панель</h1>
<nav class="tabs">
  <a href="#/admin/users">Пользователи</a>
  <a href="#/admin/scanner">Обслуживание</a>
  <a href="#/admin/sections">Разделы</a>
  <a href="#/admin/backups">Бэкапы</a>
  <a href="#/admin/convert">Конвертация</a>
</nav>

{#if error}<p class="err">{error}</p>{/if}
<!-- The card is part of the page shell: labels render at once and the numbers
     fill reserved slots when the dashboard answers — nothing below it moves
     (no layout shift). -->
<div class="card statcard" aria-busy={!d}>
  <table class="stats">
    <tbody>
      {#each statGroups as g (g.title)}
        <tr class="ghead"><th colspan="2">{g.title}</th></tr>
        {#each g.rows as row (row.key)}
          <tr>
            <td class="lblcell">
              {#if row.href}<a href={row.href}>{row.label}</a>{:else}{row.label}{/if}
              {#if row.hint}<span class="hintline muted">{row.hint}</span>{/if}
            </td>
            <td class="val" class:warnval={d && row.warn && d[row.key] > 0} class:okval={d && row.warn && d[row.key] === 0}>
              {#if d}{fmtNum(d[row.key])}{:else}<span class="skeleton numph" aria-hidden="true"></span>{/if}
            </td>
          </tr>
        {/each}
      {/each}
    </tbody>
  </table>
</div>



<style>

  .tabs {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
    margin: var(--space-2) 0 var(--space-5);
  }
  .tabs a {
    display: inline-block;
    padding: var(--space-1) var(--space-3);
    border: 1px solid var(--border);
    border-radius: var(--radius-pill);
    font-size: var(--fs-sm);
    text-decoration: none;
    background: var(--bg-secondary);
  }
  .tabs a:hover {
    border-color: var(--accent);
    color: var(--accent);
  }
  .statcard {
    max-width: 560px;
    padding: var(--space-2) var(--space-3);
  }
  /* Placeholder the width/height of a typical number, so the row keeps its
     size while the dashboard loads. */
  .numph {
    display: inline-block;
    width: 3.5em;
    height: 1em;
    vertical-align: middle;
    border-radius: var(--radius-sm, 4px);
  }
  .stats {
    width: 100%;
    border-collapse: collapse;
  }
  .stats .ghead th {
    text-align: left;
    color: var(--text-secondary);
    font-size: var(--fs-xs);
    font-weight: var(--weight-semibold);
    text-transform: uppercase;
    letter-spacing: 0.05em;
    padding: var(--space-3) 0 var(--space-1);
  }
  .stats tr:first-child.ghead th {
    padding-top: var(--space-1);
  }
  .stats td {
    padding: 0.35rem 0;
    border-top: 1px solid var(--border);
    vertical-align: middle;
  }
  .lblcell a {
    color: var(--text-primary);
    text-decoration: underline;
    text-decoration-color: var(--border);
    text-underline-offset: 3px;
  }
  .lblcell a:hover {
    color: var(--accent);
    text-decoration-color: var(--accent);
  }
  .hintline {
    display: block;
    font-size: var(--fs-xs);
  }
  .val {
    text-align: right;
    font-size: var(--fs-md);
    font-weight: var(--weight-semibold);
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
    padding-left: var(--space-3);
  }
  .val.warnval {
    color: var(--warning);
  }
  .val.okval {
    color: var(--success);
  }
</style>
