<script lang="ts">
  import { api } from '../api/client';
  import type { VideoContainer, VideoItem } from '../api/types';
  import VideoGrid from '../lib/VideoGrid.svelte';
  import { confirmModal, promptModal } from '../lib/modal';
  import { user } from '../stores/auth';

  export let params: { id?: string } = {};

  let container: VideoContainer | null = null;
  let containers: VideoContainer[] = [];
  let items: VideoItem[] = [];
  let crumbs: VideoContainer[] = [];
  let error = '';
  $: isAdmin = $user?.role === 'admin';
  let coverInput: HTMLInputElement;
  let coverBust = 0;

  let loadedId = '';
  $: if (params.id && params.id !== loadedId) {
    loadedId = params.id;
    void load(params.id);
  }

  async function load(id: string) {
    error = '';
    try {
      const res = await api.get<{
        container: VideoContainer;
        containers: VideoContainer[];
        items: VideoItem[];
        breadcrumb?: VideoContainer[];
      }>('/containers/' + id);
      container = res.container;
      containers = res.containers ?? [];
      items = res.items ?? [];
      crumbs = res.breadcrumb ?? [];
    } catch (e) {
      error = (e as Error).message;
    }
  }

  async function rename() {
    if (!container) return;
    const name = await promptModal('Название', container.title);
    if (name == null || !name.trim()) return;
    await api.put(`/admin/containers/${container.id}`, { title: name.trim() });
    container = { ...container, title: name.trim() };
  }
  async function uploadCover(e: Event) {
    const file = (e.target as HTMLInputElement).files?.[0];
    if (!file || !container) return;
    const fd = new FormData();
    fd.append('cover', file);
    const res = await fetch(`/api/v1/admin/containers/${container.id}/cover`, {
      method: 'POST',
      credentials: 'include',
      body: fd,
    });
    if (res.ok) coverBust++;
    else await confirmModal('Не удалось загрузить обложку', { ok: 'OK' });
  }
  async function remove() {
    if (!container) return;
    if (!(await confirmModal(`Удалить «${container.title}»? Вложенные удалятся, элементы станут без контейнера.`, { ok: 'Удалить', danger: true }))) return;
    await api.del(`/admin/containers/${container.id}`);
    history.back();
  }
</script>

{#if error}<p class="err">{error}</p>{/if}
{#if container}
  {#if crumbs.length}
    <div class="crumbs">
      {#each crumbs as c (c.id)}
        <a href={'#/video/containers/' + c.id}>{c.title}</a><span class="sep">/</span>
      {/each}
      <span class="cur">{container.title}</span>
    </div>
  {/if}
  <div class="head">
    <h1>{container.title}</h1>
    {#if isAdmin}
      <div class="adminbtns">
        <button on:click={rename}>Переименовать</button>
        <button on:click={() => coverInput.click()}>Обложка…</button>
        <button class="danger" on:click={remove}>Удалить</button>
        <input type="file" accept="image/*" bind:this={coverInput} on:change={uploadCover} style="display:none" />
      </div>
    {/if}
  </div>
  {#key coverBust}
    <VideoGrid {containers} {items} display="grid" />
  {/key}
{/if}

<style>
  .err {
    color: var(--danger);
  }
  .head {
    display: flex;
    align-items: center;
    gap: 1rem;
  }
  .head h1 {
    margin: 0;
  }
  .adminbtns {
    margin-left: auto;
    display: flex;
    gap: 0.5rem;
  }
  .danger {
    color: var(--danger);
  }
  .crumbs {
    font-size: 0.9rem;
    color: var(--text-secondary);
    margin-bottom: 0.25rem;
  }
  .crumbs a {
    color: var(--text-secondary);
    text-decoration: none;
  }
  .crumbs a:hover {
    color: var(--accent);
  }
  .crumbs .sep {
    margin: 0 0.4rem;
  }
  .crumbs .cur {
    color: var(--text-primary);
  }
</style>
