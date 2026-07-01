<script lang="ts">
  import { api } from '../api/client';
  import { push } from 'svelte-spa-router';
  import type { UserSettings, VideoContainer, VideoItem } from '../api/types';
  import VideoPlayer from '../video/VideoPlayer.svelte';
  import EditModal from '../lib/EditModal.svelte';
  import FileInfoModal from '../lib/FileInfoModal.svelte';
  import { confirmModal } from '../lib/modal';
  import { user } from '../stores/auth';

  export let params: { id?: string } = {};

  let item: VideoItem | null = null;
  let crumbs: VideoContainer[] = [];
  let audioTracks: { index: number; language: string; is_default?: boolean }[] = [];
  let langPriority: string[] = ['en'];
  let nextHref = '';
  let prevHref = '';
  let error = '';
  $: isAdmin = $user?.role === 'admin';
  let editing = false;
  let info: { title: string; fields: { name: string; value: string }[] } | null = null;
  async function showInfo() {
    if (!params.id) return;
    try {
      info = await api.get(`/admin/items/${params.id}/info`);
    } catch (e) {
      info = { title: item?.title ?? '', fields: [{ name: 'error', value: (e as Error).message }] };
    }
  }

  let loadedId = '';
  $: if (params.id && params.id !== loadedId) {
    loadedId = params.id;
    void load(params.id);
  }

  async function load(id: string) {
    error = '';
    try {
      const res = await api.get<{
        item: VideoItem;
        audio_tracks: typeof audioTracks;
        next_id?: string;
        prev_id?: string;
        breadcrumb?: VideoContainer[];
      }>('/items/' + id);
      item = res.item;
      crumbs = res.breadcrumb ?? [];
      audioTracks = res.audio_tracks ?? [];
      nextHref = res.next_id ? '/video/items/' + res.next_id : '';
      prevHref = res.prev_id ? '/video/items/' + res.prev_id : '';
      try {
        const s = await api.get<{ settings: UserSettings }>('/users/me/settings');
        langPriority = s.settings?.audio_lang_priority ?? ['en'];
      } catch {
        /* defaults */
      }
    } catch (e) {
      error = (e as Error).message;
    }
  }

  async function save(e: CustomEvent<Record<string, string | number>>) {
    if (!item) return;
    const v = e.detail;
    await api.put(`/admin/items/${item.id}`, {
      title: String(v.title ?? ''),
      year: Number(v.year) || 0,
      description: String(v.description ?? ''),
    });
    item = { ...item, title: String(v.title ?? item.title), description: String(v.description ?? '') };
    editing = false;
  }
  async function remove() {
    if (!item) return;
    if (!(await confirmModal(`Удалить «${item.title}» из базы?`, { ok: 'Удалить', danger: true }))) return;
    await api.del(`/admin/items/${item.id}`);
    if (crumbs.length) push('/video/containers/' + crumbs[crumbs.length - 1].id);
    else history.back();
  }
</script>

{#if error}<p class="err">{error}</p>{/if}
{#if item && params.id}
  <div class="crumbs">
    {#each crumbs as c (c.id)}
      <a href={'#/video/containers/' + c.id}>{c.title}</a><span class="sep">/</span>
    {/each}
    <span class="cur">{item.title}{#if item.year} ({item.year}){/if}</span>
    {#if isAdmin}
      <span class="adminbtns">
        <button on:click={showInfo}>О файле</button>
        <button on:click={() => (editing = true)}>Редактировать</button>
        <button class="danger" on:click={remove}>Удалить</button>
      </span>
    {/if}
  </div>

  {#if info}
    <FileInfoModal title={info.title} fields={info.fields} on:close={() => (info = null)} />
  {/if}

  <VideoPlayer
    mediaType="item"
    mediaId={params.id}
    {audioTracks}
    {langPriority}
    {nextHref}
    {prevHref}
    totalDuration={item.duration_seconds ?? 0}
  />
  {#if item.description}<p class="muted">{item.description}</p>{/if}
{/if}

{#if editing && item}
  <EditModal
    title="Редактирование"
    fields={[
      { key: 'title', label: 'Название', value: item.title ?? '' },
      { key: 'year', label: 'Год', value: item.year ?? 0, type: 'number' },
      { key: 'description', label: 'Описание', value: item.description ?? '', type: 'textarea' },
    ]}
    on:save={save}
    on:close={() => (editing = false)}
  />
{/if}

<style>
  .err {
    color: var(--danger);
  }
  .crumbs {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.4rem;
    margin-bottom: 0.5rem;
  }
  .crumbs a {
    color: var(--text-secondary);
  }
  .crumbs a:hover {
    color: var(--accent);
  }
  .crumbs .sep {
    color: var(--text-secondary);
  }
  .crumbs .cur {
    font-weight: 600;
  }
  .adminbtns {
    margin-left: auto;
    display: flex;
    gap: 0.5rem;
  }
  .danger {
    color: var(--danger);
  }
  .muted {
    color: var(--text-secondary);
    margin-top: 1rem;
  }
</style>
