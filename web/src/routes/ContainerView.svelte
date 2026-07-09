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
  import { coverFallback } from '../lib/coverFallback';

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
  <div class="hero">
    {#if crumbs.length}
      <Crumbs items={crumbs.map((c) => ({ title: c.title, href: '#/video/containers/' + c.id }))} />
    {/if}
    <div class="heroinner">
      {#key coverBust}
        <img
          class="art"
          src={`/api/v1/covers/${container.cover_id ?? container.id}?size=512&v=${coverBust}`}
          alt=""
          use:coverFallback={'film'}
        />
      {/key}
      <div class="meta">
        <h1>{container.title}</h1>
        <p class="stats muted">элементов: {(content.groups?.length ?? 0) + (content.leaves?.length ?? 0)}</p>
        <div class="heroactions">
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
            <button on:click={rename}>Переименовать</button>
            <button on:click={() => (showPick = true)}>Обложка…</button>
            <button class="danger" on:click={remove}>Удалить</button>
          {/if}
        </div>
      </div>
    </div>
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
  /* Hero-шапка в стиле страницы исполнителя (компактная). */
  .hero {
    background: linear-gradient(
      145deg,
      color-mix(in srgb, var(--accent) 22%, var(--bg-elevated)),
      var(--bg-elevated) 65%
    );
    border-radius: var(--radius-lg, 12px);
    padding: var(--space-2) var(--space-4) var(--space-3);
    box-shadow: var(--shadow-1);
    margin-bottom: var(--space-4);
  }
  .heroinner {
    display: flex;
    align-items: center;
    gap: var(--space-4);
    margin-top: var(--space-2);
  }
  @media (max-width: 600px) {
    .heroinner {
      flex-direction: column;
      align-items: flex-start;
      gap: var(--space-3);
    }
  }
  .hero .meta {
    flex: 1;
    min-width: 0;
  }
  .hero h1 {
    margin: 0 0 var(--space-1);
    font-size: var(--fs-lg);
  }
  .stats {
    margin: 0 0 var(--space-2);
    font-size: var(--fs-sm);
  }
  .heroactions {
    display: flex;
    gap: var(--space-2);
    flex-wrap: wrap;
    align-items: center;
  }
  .hero .art {
    width: 110px;
    height: 110px;
    border-radius: var(--radius-md);
    object-fit: cover;
    flex: 0 0 auto;
    box-shadow: var(--shadow-2);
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
