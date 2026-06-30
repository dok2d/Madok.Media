<script lang="ts">
  import { api } from '../api/client';
  import { push } from 'svelte-spa-router';
  import type { UserSettings } from '../api/types';
  import VideoPlayer from '../video/VideoPlayer.svelte';
  import EditModal from '../lib/EditModal.svelte';
  import { confirmModal } from '../lib/modal';
  import { user } from '../stores/auth';

  export let params: { id?: string } = {};
  let title = '';
  let description = '';
  let seriesId = '';
  let seriesTitle = '';
  let seasonNum = 0;
  let audioTracks: { index: number; language: string; is_default?: boolean }[] = [];
  let langPriority: string[] = ['en'];
  let nextHref = '';
  let prevHref = '';
  let dur = 0;
  let error = '';
  $: isAdmin = $user?.role === 'admin';
  let editing = false;

  // Reload metadata when the episode id changes; the player itself now switches
  // source in place (no remount), so playback continues seamlessly (#2).
  let loadedId = '';
  $: if (params.id && params.id !== loadedId) {
    loadedId = params.id;
    void load(params.id);
  }

  async function load(id: string) {
    error = '';
    try {
      const res = await api.get<{
        episode: { title: string; description?: string; duration_seconds?: number };
        audio_tracks: typeof audioTracks;
        next_id?: string;
        prev_id?: string;
        season_number?: number;
        series_id?: string;
        series_title?: string;
      }>('/episodes/' + id);
      title = res.episode.title;
      description = res.episode.description ?? '';
      dur = res.episode.duration_seconds ?? 0;
      seriesId = res.series_id ?? '';
      seriesTitle = res.series_title ?? '';
      seasonNum = res.season_number ?? 0;
      audioTracks = res.audio_tracks ?? [];
      nextHref = res.next_id ? '/video/episodes/' + res.next_id : '';
      prevHref = res.prev_id ? '/video/episodes/' + res.prev_id : '';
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
    const v = e.detail;
    await api.put(`/admin/episodes/${params.id}`, {
      title: String(v.title ?? ''),
      description: String(v.description ?? ''),
    });
    title = String(v.title ?? title);
    editing = false;
  }
  async function remove() {
    if (!(await confirmModal(`Удалить эпизод «${title}» из базы?`, { ok: 'Удалить', danger: true }))) return;
    await api.del(`/admin/episodes/${params.id}`);
    if (seriesId) push('/video/series/' + seriesId);
    else push('/video/series');
  }
</script>

{#if error}<p class="err">{error}</p>{/if}
{#if params.id}
  <!-- Breadcrumb: Series / Season N / Episode -->
  <div class="crumbs">
    {#if seriesTitle}
      <a href={'#/video/series/' + seriesId}>{seriesTitle}</a>
      <span class="sep">/</span>
      <a href={`#/video/series/${seriesId}`}>Сезон {seasonNum}</a>
      <span class="sep">/</span>
    {/if}
    <span class="cur">{title || 'Эпизод'}</span>
    {#if isAdmin}
      <span class="adminbtns">
        <button on:click={() => (editing = true)}>Редактировать</button>
        <button class="danger" on:click={remove}>Удалить</button>
      </span>
    {/if}
  </div>

  <VideoPlayer
    mediaType="episode"
    mediaId={params.id}
    {audioTracks}
    {langPriority}
    {nextHref}
    {prevHref}
    totalDuration={dur}
  />
  {#if description}<p class="muted">{description}</p>{/if}
{/if}

{#if editing}
  <EditModal
    title="Редактирование эпизода"
    fields={[
      { key: 'title', label: 'Название', value: title },
      { key: 'description', label: 'Описание', value: description , type: 'textarea' },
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
