<script lang="ts">
  import { coverFallback } from './coverFallback';
  import { createEventDispatcher } from 'svelte';
  import { confirmModal } from './modal';
  import { api } from '../api/client';
  import type { Track } from '../api/types';
  import { engine } from '../audio/engine';
  import { player } from '../stores/player';
  import { user } from '../stores/auth';
  import EditModal from './EditModal.svelte';
  import FileInfoModal from './FileInfoModal.svelte';
  import ArtistLinks from './ArtistLinks.svelte';
  import { fmtDurationBlank } from './format';
  import Menu from './Menu.svelte';
  import Icon from './Icon.svelte';
  import PlaylistPicker from './PlaylistPicker.svelte';

  $: isAdmin = $user?.role === 'admin';
  let editing: Track | null = null;
  let info: { title: string; fields: { name: string; value: string }[] } | null = null;

  async function showInfo(t: Track) {
    openMenu = null;
    try {
      info = await api.get(`/admin/tracks/${t.id}/info`);
    } catch (e) {
      info = { title: t.title, fields: [{ name: 'error', value: (e as Error).message }] };
    }
  }

  export let tracks: Track[];
  // context lets dislike physically remove a track from a playlist (scenario B).
  export let context: { type: 'playlist' | 'favorites' | 'catalog'; id?: string } = { type: 'catalog' };
  // highlight: id of a track to softly highlight (e.g. opened from the player).
  export let highlight = '';
  // compact: queue/playlist style — cover thumb instead of number, artist inline
  // after the title, no album column. This is the standard list format across
  // the app; pass compact={false} for the legacy column layout.
  export let compact = true;
  // reorderable: drag handle per row; on drop dispatches `reorder` with the new
  // id order — persisting it is the parent's job (playlist page → PUT order).
  export let reorderable = false;

  const dispatch = createEventDispatcher<{ changed: void; reorder: string[] }>();

  // Pointer-based drag reorder (mouse + touch) — same approach as Queue.svelte.
  let dragIndex = -1;
  let dragMoved = false;
  function startDrag(i: number, e: PointerEvent) {
    dragIndex = i;
    dragMoved = false;
    (e.currentTarget as HTMLElement).setPointerCapture?.(e.pointerId);
  }
  let tbodyEl: HTMLElement | null = null;
  function onDragMove(e: PointerEvent) {
    if (dragIndex < 0) return;
    // Проп tracks мог смениться извне (догоняющий load() от on:changed) —
    // индекс мог выйти за границы; тогда прекращаем без коммита.
    if (dragIndex >= tracks.length) {
      dragIndex = -1;
      dragMoved = false;
      return;
    }
    const row = (document.elementFromPoint(e.clientX, e.clientY) as HTMLElement | null)?.closest(
      'tr[data-idx]',
    ) as HTMLElement | null;
    // Только строки СВОЕЙ таблицы: глобальный elementFromPoint иначе цеплял
    // индексы чужого TrackList на странице.
    if (!row || (tbodyEl && !tbodyEl.contains(row))) return;
    const target = Number(row.dataset.idx);
    if (!Number.isNaN(target) && target < tracks.length && target !== dragIndex) {
      const next = tracks.slice();
      const [moved] = next.splice(dragIndex, 1);
      next.splice(target, 0, moved);
      tracks = next;
      dragIndex = target;
      dragMoved = true;
    }
  }
  function endDrag() {
    if (dragIndex < 0) return;
    dragIndex = -1;
    if (dragMoved) dispatch('reorder', tracks.map((t) => t.id));
    dragMoved = false;
  }
  // The currently sounding track (any tab): its row gets the accent + animated
  // bars, so "what exactly is playing" is visible right in the list.
  $: nowId = $player.radio ? '' : ($player.queue[$player.activeIndex]?.id ?? '');
  let openMenu: string | null = null;
  let pickingFor: Track | null = null; // track being added via the playlist picker


  function toggleMenu(id: string) {
    openMenu = openMenu === id ? null : id;
  }

  function play(i: number) {
    void engine.playQueue(tracks, i);
    openMenu = null;
  }
  function addQueue(t: Track) {
    void engine.appendToQueue([t]);
    openMenu = null;
  }
  function playNext(t: Track) {
    void engine.playNextInQueue(t);
    openMenu = null;
  }
  function waveFrom(t: Track) {
    void engine.playWaveFromTrack(t);
    openMenu = null;
  }
  async function like(t: Track) {
    await toggleFav(t, true);
    openMenu = null;
  }
  // Сердечко в строке: оптимистичный тумблер лайка.
  async function toggleFav(t: Track, forceOn = false) {
    const next = forceOn ? true : !t.favorite;
    t.favorite = next;
    tracks = tracks; // reactivity
    try {
      if (next) await api.post(`/favorites/tracks/${t.id}`);
      else await api.del(`/favorites/tracks/${t.id}`);
    } catch {
      t.favorite = !next;
      tracks = tracks;
    }
  }
  async function dislike(t: Track) {
    await api.post(`/dislikes/tracks/${t.id}`);
    if (context.type === 'playlist' && context.id) {
      try {
        await api.del(`/playlists/${context.id}/tracks/${t.id}`);
      } catch {
        /* playlist track-removal lands in stage 11 */
      }
    }
    tracks = tracks.filter((x) => x.id !== t.id); // optimistic local removal
    openMenu = null;
    dispatch('changed');
  }
  async function addToPlaylist(t: Track, playlistId: string) {
    try {
      await api.post(`/playlists/${playlistId}/tracks`, { track_id: t.id });
    } catch {
      /* stage 11 */
    }
    pickingFor = null;
  }

  function startEdit(t: Track) {
    editing = t;
    openMenu = null;
  }
  async function saveEdit(e: CustomEvent<Record<string, string | number>>) {
    if (!editing) return;
    const v = e.detail;
    await api.put(`/admin/tracks/${editing.id}`, {
      title: String(v.title ?? ''),
      artist: String(v.artist ?? ''),
      album: String(v.album ?? ''),
      year: Number(v.year) || 0,
      track_no: Number(v.track_no) || 0,
      disc_no: Number(v.disc_no) || 0,
    });
    // reflect locally
    tracks = tracks.map((x) =>
      x.id === editing!.id
        ? {
            ...x,
            title: String(v.title ?? x.title),
            artist_name: String(v.artist ?? x.artist_name),
            album_title: String(v.album ?? x.album_title),
          }
        : x,
    );
    editing = null;
    dispatch('changed');
  }
  async function adminDelete(t: Track) {
    if (!(await confirmModal(`Удалить трек «${t.title}» из базы? (мягкое удаление, файл не трогается)`, { ok: 'Удалить', danger: true }))) return;
    await api.del(`/admin/tracks/${t.id}`);
    tracks = tracks.filter((x) => x.id !== t.id);
    openMenu = null;
    dispatch('changed');
  }
</script>

{#if tracks.length === 0}
  <p class="muted">Здесь пока ничего нет.</p>
{:else}
  <table class="tl">
    <tbody bind:this={tbodyEl}>
      {#each tracks as t, i (t.id)}
        <tr id={'track-' + t.id} class:hl={t.id === highlight} class:playing={t.id === nowId} class:dragging={i === dragIndex} data-idx={i}>
          {#if reorderable}
            <td class="grip">
              <button
                class="griphandle"
                title="Перетащите, чтобы изменить порядок"
                aria-label="Переместить"
                on:pointerdown={(e) => startDrag(i, e)}
                on:pointermove={onDragMove}
                on:pointerup={endDrag}
                on:pointercancel={endDrag}>⠿</button
              >
            </td>
          {/if}
          {#if compact}
            <td class="cov">
              <button
                class="covbtn"
                on:click={() => (t.id === nowId ? engine.togglePlay() : play(i))}
                aria-label={t.id === nowId ? 'Пауза' : 'Воспроизвести'}
              >
                {#if t.album_id}<img src={`/api/v1/covers/${t.album_id}?size=128`} alt="" loading="lazy" use:coverFallback={'music'} />
                {:else}<span class="ph"><Icon name="music" size={16} /></span>{/if}
                {#if t.id === nowId}
                  <span class="eqbars" class:paused={!$player.isPlaying}><i></i><i></i><i></i></span>
                {/if}
              </button>
            </td>
            <td class="title">
              {#if t.album_id}
                <a class="titlelink" href={`#/music/albums/${t.album_id}?track=${t.id}`}>{t.title}</a>
              {:else}{t.title}{/if}{#if t.artist_name || t.artists?.length}<span class="inlineartist">
                  — <ArtistLinks artists={t.artists} artistId={t.artist_id} artistName={t.artist_name} /></span
                >{/if}
            </td>
          {:else}
            <td class="num">
              {#if t.id === nowId}
                <button class="link" on:click={() => engine.togglePlay()} aria-label="Пауза">
                  <span class="eqbars inline" class:paused={!$player.isPlaying}><i></i><i></i><i></i></span>
                </button>
              {:else}
                <button class="link" on:click={() => play(i)} aria-label="Воспроизвести"><Icon name="play" size={14} /></button>
              {/if}
            </td>
            <td class="title">
              {#if t.album_id}
                <a class="titlelink" href={`#/music/albums/${t.album_id}?track=${t.id}`}>{t.title}</a>
              {:else}{t.title}{/if}
            </td>
            <td class="muted">
              <ArtistLinks artists={t.artists} artistId={t.artist_id} artistName={t.artist_name} />
            </td>
            <td class="muted col-album">
              {#if t.album_id}<a href={'#/music/albums/' + t.album_id}>{t.album_title ?? ''}</a
                >{:else}{t.album_title ?? ''}{/if}
            </td>
          {/if}
          <td class="fav">
            <button
              class="favbtn"
              class:on={t.favorite}
              title={t.favorite ? 'Убрать из избранного' : 'В избранное'}
              on:click|stopPropagation={() => toggleFav(t)}
              aria-label="Избранное"><Icon name="heart" size={15} /></button
            >
          </td>
          <td class="muted dur">{fmtDurationBlank(t.duration_seconds)}</td>
          <td class="actions">
            <button class="link" on:click={() => toggleMenu(t.id)} aria-label="Действия"><Icon name="more" size={18} /></button>
            {#if openMenu === t.id}
              <Menu on:close={() => (openMenu = null)}>
                <button on:click={() => play(i)}>Воспроизвести</button>
                <button on:click={() => addQueue(t)}>В очередь</button>
                <button on:click={() => playNext(t)}>После текущего</button>
                <button on:click={() => waveFrom(t)} title="Бесконечная подборка максимально похожих треков"
                  ><Icon name="wave" size={13} /> Волна по треку</button
                >
                <button on:click={() => like(t)}>Лайк</button>
                <button class="danger" on:click={() => dislike(t)}>Дизлайк</button>
                <button on:click={() => { api.download(`/audio/download/${t.id}`); openMenu = null; }}
                  >Скачать</button
                >
                <button on:click={() => { openMenu = null; pickingFor = t; }}>В плейлист…</button>
                {#if t.album_id}<a href={'#/music/albums/' + t.album_id}>К альбому</a>{/if}
                {#if isAdmin}
                  <div class="sep">Админ:</div>
                  <button on:click={() => showInfo(t)}>О файле</button>
                  <button on:click={() => startEdit(t)}>Редактировать</button>
                  <button class="danger" on:click={() => adminDelete(t)}>Удалить из базы</button>
                {/if}
              </Menu>
            {/if}
          </td>
        </tr>
      {/each}
    </tbody>
  </table>
{/if}

{#if pickingFor}
  <PlaylistPicker
    trackId={pickingFor.id}
    on:pick={(e) => pickingFor && addToPlaylist(pickingFor, e.detail.id)}
    on:close={() => (pickingFor = null)}
  />
{/if}

{#if editing}
  <EditModal
    title="Редактирование трека"
    fields={[
      { key: 'title', label: 'Название', value: editing.title ?? '' },
      { key: 'artist', label: 'Исполнитель', value: editing.artist_name ?? '' },
      { key: 'album', label: 'Альбом', value: editing.album_title ?? '' },
      { key: 'year', label: 'Год', value: editing.year ?? 0, type: 'year' },
      { key: 'track_no', label: '№ трека', value: editing.track_no ?? 0, type: 'number' },
      { key: 'disc_no', label: '№ диска', value: editing.disc_no ?? 0, type: 'number' },
    ]}
    on:save={saveEdit}
    on:close={() => (editing = null)}
  />
{/if}

{#if info}
  <FileInfoModal title={info.title} fields={info.fields} on:close={() => (info = null)} />
{/if}

<style>
  .fav {
    width: 34px;
    text-align: center;
  }
  .favbtn {
    background: none;
    border: none;
    padding: 0.2rem;
    color: var(--text-secondary);
    cursor: pointer;
    opacity: 0;
    transition: opacity 0.12s ease, color 0.12s ease;
  }
  tr:hover .favbtn,
  .favbtn:focus-visible {
    opacity: 1;
  }
  .favbtn:hover {
    color: var(--accent);
  }
  .favbtn.on {
    opacity: 1;
    color: var(--accent);
  }
  .favbtn.on :global(svg) {
    fill: currentColor;
  }

  .tl {
    width: 100%;
    border-collapse: collapse;
  }
  .tl td {
    padding: 0.35rem 0.5rem;
    border-bottom: 1px solid var(--border);
  }
  .grip {
    width: 1.6rem;
  }
  .griphandle {
    border: none;
    background: none;
    color: var(--text-secondary);
    cursor: grab;
    touch-action: none; /* let us handle touch drag without the page scrolling */
    padding: 0.3rem;
    font-size: 1rem;
  }
  .griphandle:active {
    cursor: grabbing;
  }
  tr.dragging {
    background: color-mix(in srgb, var(--accent) 15%, transparent);
  }
  .num {
    width: 2rem;
  }
  .cov {
    width: 48px;
  }
  .covbtn {
    border: none;
    background: none;
    padding: 0;
    cursor: pointer;
    width: 40px;
    height: 40px;
    display: block;
  }
  .covbtn img {
    width: 40px;
    height: 40px;
    border-radius: 4px;
    object-fit: cover;
  }
  .covbtn .ph {
    display: flex;
    align-items: center;
    justify-content: center;
    width: 40px;
    height: 40px;
    border-radius: 4px;
    background: var(--bg-secondary);
    color: var(--text-secondary);
  }
  .inlineartist {
    color: var(--text-secondary);
  }
  .dur {
    text-align: right;
    width: 4rem;
  }
  .actions {
    position: relative;
    width: 2.5rem;
    text-align: right;
  }
  .actions .link {
    padding: 0.45rem;
    min-width: 36px;
    min-height: 36px;
    line-height: 1;
    border-radius: var(--radius-xs);
  }
  .actions .link:hover {
    background: var(--bg-secondary);
  }
  /* Comfortable touch targets on coarse pointers (44px Apple HIG minimum). */
  @media (pointer: coarse) {
    .actions .link {
      min-width: 44px;
      min-height: 44px;
    }
  }
  .muted {
    color: var(--text-secondary);
  }
  /* Narrow screens / TV: drop the album column so the table never overflows. */
  @media (max-width: 640px) {
    .col-album {
      display: none;
    }
    .tl td {
      padding: 0.45rem 0.4rem;
    }
    .dur {
      width: 3rem;
    }
  }
  .link {
    border: none;
    background: none;
    color: var(--accent);
    cursor: pointer;
  }
  .titlelink {
    color: var(--text-primary);
    text-decoration: none;
  }
  .titlelink:hover {
    color: var(--accent);
    text-decoration: underline;
  }
  tr.hl {
    background: color-mix(in srgb, var(--accent) 18%, transparent);
  }
  .tl td a:hover {
    text-decoration: underline;
  }
  tr.playing .title,
  tr.playing .title .titlelink {
    color: var(--accent);
    font-weight: var(--weight-semibold);
  }
  .covbtn {
    position: relative;
  }
  .eqbars {
    position: absolute;
    inset: 0;
    display: flex;
    align-items: flex-end;
    justify-content: center;
    gap: 2px;
    padding-bottom: 6px;
    background: var(--overlay);
    border-radius: inherit;
  }
  .eqbars.inline {
    position: static;
    background: none;
    padding: 0;
    height: 14px;
    width: 16px;
  }
  .eqbars i {
    width: 3px;
    background: var(--accent);
    border-radius: 1px;
    animation: eqbar 0.9s ease-in-out infinite;
  }
  .eqbars.inline i {
    background: var(--accent);
  }
  .eqbars:not(.inline) i {
    background: #fff;
  }
  .eqbars i:nth-child(1) { height: 40%; animation-delay: 0s; }
  .eqbars i:nth-child(2) { height: 80%; animation-delay: 0.25s; }
  .eqbars i:nth-child(3) { height: 55%; animation-delay: 0.5s; }
  .eqbars.paused i {
    animation-play-state: paused;
  }
  @keyframes eqbar {
    0%, 100% { transform: scaleY(0.5); }
    50% { transform: scaleY(1); }
  }
</style>
