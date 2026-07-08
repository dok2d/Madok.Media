<script lang="ts">
  import { onMount } from 'svelte';
  import { onPasteImage } from '../lib/pasteImage';
  import ImagePickModal from '../lib/ImagePickModal.svelte';
  import { api } from '../api/client';
  import type { SectionContent } from '../api/types';
  import MediaGrid from '../lib/MediaGrid.svelte';
  import Crumbs from '../lib/Crumbs.svelte';
  import Icon from '../lib/Icon.svelte';
  import { fmtDurationBlank } from '../lib/format';
  import { confirmModal, promptModal } from '../lib/modal';
  import { user } from '../stores/auth';

  export let params: { id?: string } = {};

  let content: SectionContent | null = null;
  let error = '';
  $: isAdmin = $user?.role === 'admin';
  let showPick = false;
  let coverBust = 0;

  let loadedId = '';
  $: if (params.id && params.id !== loadedId) {
    loadedId = params.id;
    void load(params.id);
  }

  let reqSeq = 0;
  async function load(id: string) {
    const my = ++reqSeq;
    error = '';
    try {
      const res = await api.get<SectionContent>('/containers/' + id);
      if (my !== reqSeq) return; // superseded by a newer navigation
      content = res;
    } catch (e) {
      if (my === reqSeq) error = (e as Error).message;
    }
  }

  $: container = content?.container ?? null;
  $: crumbs = content?.breadcrumb ?? [];
  $: resume = content?.resume ?? null;

  async function rename() {
    if (!container) return;
    const name = await promptModal('Название', container.title);
    if (name == null || !name.trim()) return;
    await api.put(`/admin/containers/${container.id}`, { title: name.trim() });
    if (content?.container) content = { ...content, container: { ...content.container, title: name.trim() }, title: name.trim() };
  }
  async function uploadCoverFile(file: File) {
    if (!container) return;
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
  onMount(() =>
    onPasteImage((f) => void uploadCoverFile(f), {
      confirm: 'Установить изображение из буфера обложкой?',
      when: () => isAdmin,
    }),
  );

  async function remove() {
    if (!container) return;
    if (!(await confirmModal(`Удалить «${container.title}»? Вложенные удалятся, элементы станут без контейнера.`, { ok: 'Удалить', danger: true }))) return;
    await api.del(`/admin/containers/${container.id}`);
    history.back();
  }
</script>

{#if error}<p class="err">{error}</p>{/if}
{#if container && content}
  {#if crumbs.length}
    <Crumbs
      items={crumbs.map((c) => ({ title: c.title, href: '#/video/containers/' + c.id }))}
      current={container.title}
    />
  {/if}
  <div class="head">
    <h1>{container.title}</h1>
    {#if resume}
      <a class="resume" href={'#/video/items/' + resume.item_id} title="Продолжить просмотр">
        <Icon name="play" size={14} />
        <span class="rtxt">
          {resume.position_seconds > 5 ? 'Продолжить' : 'Следующая серия'}:
          {#if resume.season}{resume.season} · {/if}{resume.title}
          {#if resume.position_seconds > 5}<span class="rpos">с {fmtDurationBlank(resume.position_seconds)}</span>{/if}
        </span>
      </a>
    {/if}
    {#if isAdmin}
      <div class="adminbtns">
        <button on:click={rename}>Переименовать</button>
        <button on:click={() => (showPick = true)}>Обложка…</button>
        <button class="danger" on:click={remove}>Удалить</button>
      </div>
    {/if}
  </div>
  {#key coverBust}
    <MediaGrid groups={content.groups} leaves={content.leaves} display={content.display} />
  {/key}
{/if}

{#if showPick}
  <ImagePickModal
    title="Обложка"
    on:close={() => (showPick = false)}
    on:pick={(e) => {
      showPick = false;
      void uploadCoverFile(e.detail);
    }}
  />
{/if}

<style>
  .err {
    color: var(--danger);
  }
  .head {
    display: flex;
    align-items: center;
    gap: 1rem;
    flex-wrap: wrap; /* телефон: админ-кнопки переносятся под заголовок */
  }
  .head h1 {
    margin: 0;
  }
  .adminbtns {
    margin-left: auto;
    display: flex;
    gap: 0.5rem;
  }
  .resume {
    display: inline-flex;
    align-items: center;
    gap: 0.4rem;
    padding: 0.3rem 0.75rem;
    border-radius: var(--radius-pill);
    background: var(--accent);
    color: var(--accent-text);
    text-decoration: none;
    font-size: var(--fs-sm);
    max-width: 60%;
  }
  .resume:hover {
    background: var(--accent-hover, var(--accent));
  }
  .rtxt {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .rpos {
    opacity: 0.85;
    margin-left: 0.25rem;
  }
  .danger {
    color: var(--danger);
  }
</style>
