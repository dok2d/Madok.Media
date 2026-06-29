<script lang="ts">
  import { api } from '../api/client';
  import { confirmModal } from '../lib/modal';
  import type { Movie, UserSettings } from '../api/types';
  import VideoPlayer from '../video/VideoPlayer.svelte';
  import EditModal from '../lib/EditModal.svelte';
  import { user } from '../stores/auth';
  import { push } from 'svelte-spa-router';

  export let params: { id?: string } = {};
  let movie: Movie | null = null;
  let audioTracks: { index: number; language: string; is_default?: boolean }[] = [];
  let langPriority: string[] = ['en'];
  let error = '';
  $: isAdmin = $user?.role === 'admin';
  let editing = false;

  // When arriving from an auto-advancing section, chain to the next movie in the
  // (optionally shuffled) section order so it plays automatically when this ends.
  let nextHref = '';
  $: nextHref = computeNext(params.id);
  function computeNext(id?: string): string {
    if (!id) return '';
    try {
      const raw = sessionStorage.getItem('sectionPlayback');
      if (!raw) return '';
      const sp = JSON.parse(raw) as { ids: string[]; auto: boolean };
      if (!sp.auto || !Array.isArray(sp.ids)) return '';
      const idx = sp.ids.indexOf(id);
      if (idx < 0 || idx + 1 >= sp.ids.length) return '';
      return '#/video/movies/' + sp.ids[idx + 1];
    } catch {
      return '';
    }
  }

  async function saveMovie(e: CustomEvent<Record<string, string | number>>) {
    if (!movie) return;
    const v = e.detail;
    await api.put(`/admin/movies/${movie.id}`, {
      title: String(v.title ?? ''),
      year: Number(v.year) || 0,
      description: String(v.description ?? ''),
    });
    movie = {
      ...movie,
      title: String(v.title ?? movie.title),
      description: String(v.description ?? movie.description ?? ''),
    };
    editing = false;
  }
  async function deleteMovie() {
    if (!movie) return;
    if (!(await confirmModal(`Удалить «${movie.title}» из базы?`, { ok: 'Удалить', danger: true }))) return;
    await api.del(`/admin/movies/${movie.id}`);
    push('/video/movies');
  }

  // Reload when the id changes (the router reuses this component across
  // /video/movies/:id navigations).
  let loadedId = '';
  $: if (params.id && params.id !== loadedId) {
    loadedId = params.id;
    void load(params.id);
  }

  async function load(id: string) {
    error = '';
    try {
      const res = await api.get<{ movie: Movie; audio_tracks: typeof audioTracks }>('/movies/' + id);
      movie = res.movie;
      audioTracks = res.audio_tracks ?? [];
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
</script>

{#if error}<p class="err">{error}</p>{/if}
{#if movie}
  <h1>
    {movie.title}{#if movie.year}
      ({movie.year}){/if}
  </h1>
  <div class="adminbar">
    <button on:click={() => movie && api.download(`/video/download/movie/${movie.id}`)}>Скачать</button>
    {#if isAdmin}
      <button on:click={() => (editing = true)}>Редактировать</button>
      <button class="danger" on:click={deleteMovie}>Удалить</button>
    {/if}
  </div>
  {#if params.id}
    {#key params.id}
      <VideoPlayer
        mediaType="movie"
        mediaId={params.id}
        {audioTracks}
        {langPriority}
        {nextHref}
        totalDuration={movie.duration_seconds ?? 0}
      />
    {/key}
  {/if}
  {#if movie.description}<p class="muted">{movie.description}</p>{/if}
{/if}

{#if editing && movie}
  <EditModal
    title="Редактирование"
    fields={[
      { key: 'title', label: 'Название', value: movie.title ?? '' },
      { key: 'year', label: 'Год', value: movie.year ?? 0, type: 'number' },
      { key: 'description', label: 'Описание', value: movie.description ?? '' },
    ]}
    on:save={saveMovie}
    on:close={() => (editing = false)}
  />
{/if}

<style>
  .err {
    color: var(--danger);
  }
  .muted {
    color: var(--text-secondary);
    margin-top: 1rem;
  }
  .adminbar {
    display: flex;
    gap: 0.5rem;
    margin-bottom: 0.5rem;
  }
  .danger {
    color: var(--danger);
  }
</style>
