<script lang="ts">
  import { onMount, createEventDispatcher } from 'svelte';
  import { clickOutside } from './clickOutside';
  import { player, EQ_BANDS } from '../stores/player';
  import { engine } from '../audio/engine';
  import { remoteOwnerStore } from '../audio/crosstab';
  import { scrubTheme } from '../stores/scrub';
  import { VOLUME_MIN, VOLUME_MAX } from '../audio/volume';
  import { register, hotkeyContext } from '../stores/hotkeys';
  import ArtistLinks from './ArtistLinks.svelte';
  import { fmtDuration } from './format';
  import Menu from './Menu.svelte';
  import Icon from './Icon.svelte';
  import Modal from './Modal.svelte';
  import Visualizer from './Visualizer.svelte';
  import { api } from '../api/client';
  import { promptModal, confirmModal } from './modal';

  // mini: compact one-line bar for mobile; clicking it dispatches 'expand'.
  export let mini = false;
  const dispatch = createEventDispatcher<{ expand: void }>();
  let showEq = false;
  // Lyrics panel: fetched lazily for the current track.
  let showLyrics = false;
  let lyricsText = '';
  let lyricsLoading = false;
  async function openLyrics() {
    if (!track) return;
    showLyrics = true;
    lyricsLoading = true;
    lyricsText = '';
    try {
      const r = await api.get<{ lyrics: string }>(`/tracks/${track.id}/lyrics`);
      lyricsText = r.lyrics ?? '';
    } catch {
      lyricsText = '';
    } finally {
      lyricsLoading = false;
    }
  }
  let showVis = false; // MilkDrop-style fullscreen visualizer (album-art click)
  let showOrder = false; // play-order popover
  let showSleep = false; // sleep-timer popover

  $: track = $player.queue[$player.activeIndex] ?? null;
  // Broken/missing cover (404, dead radio npCover URL) falls back to the same
  // placeholder as "no cover at all"; the flag resets whenever the source changes.
  let coverErr = false;
  $: coverSrc = $player.radio?.npCover ?? (track?.album_id ? `/api/v1/covers/${track.album_id}?size=128` : '');
  $: coverSrc, (coverErr = false);
  // Live ICY "Artist - Track" for the current radio station, if broadcast.
  $: radioNow = $player.radio?.nowPlaying ?? '';

  // ── Sleep timer: pause audio + video after a chosen delay ──
  let sleepHandle: ReturnType<typeof setTimeout> | null = null;
  let sleepEndsAt = 0; // epoch ms, 0 = off
  function pauseEverything() {
    engine.pause();
    document.querySelectorAll('video').forEach((v) => v.pause());
  }
  function setSleep(minutes: number) {
    if (sleepHandle) clearTimeout(sleepHandle);
    showSleep = false;
    if (minutes <= 0) {
      sleepHandle = null;
      sleepEndsAt = 0;
      return;
    }
    sleepEndsAt = Date.now() + minutes * 60000;
    sleepHandle = setTimeout(() => {
      pauseEverything();
      sleepHandle = null;
      sleepEndsAt = 0;
    }, minutes * 60000);
  }
  $: sleepLeftMin = sleepEndsAt ? Math.max(1, Math.round((sleepEndsAt - Date.now()) / 60000)) : 0;


  // While dragging, the trail must follow the THUMB (the input's live value),
  // not the still-playing position — otherwise they visibly detach.
  let scrubDrag: number | null = null;
  function onScrubInput(e: Event) {
    scrubDrag = Number((e.target as HTMLInputElement).value);
  }
  function onSeek(e: Event) {
    scrubDrag = null;
    engine.seek(Number((e.target as HTMLInputElement).value));
  }
  // Unitless fraction, not a %: the CSS maps it onto the THUMB-CENTER track
  // (halfThumb + (100% − thumb) × f) — a plain percentage width diverged from
  // the thumb by ±halfThumb, growing along the track.
  $: scrubFrac = $player.duration
    ? Math.min(1, (scrubDrag ?? $player.position) / $player.duration)
    : 0;
  function onVolume(e: Event) {
    engine.setVolume(Number((e.target as HTMLInputElement).value));
  }
  function onWheelVolume(e: WheelEvent) {
    e.preventDefault();
    // Fine steps in the sub-1 EQ-attenuation zone, coarse steps in the main range.
    const step = $player.volume <= 2 ? 0.2 : 2;
    engine.changeVolume(e.deltaY < 0 ? step : -step);
  }
  function onEqBand(i: number, e: Event) {
    engine.setEqBand(i, Number((e.target as HTMLInputElement).value));
  }
  function onEqWheel(i: number, e: WheelEvent) {
    e.preventDefault();
    const next = Math.max(-12, Math.min(12, $player.equalizer[i] + (e.deltaY < 0 ? 1 : -1)));
    engine.setEqBand(i, next);
  }

  // 10-band EQ presets (31..16k Hz), gains in dB within the ±12 slider range.
  const eqPresets: Record<string, number[]> = {
    Плоский: [0, 0, 0, 0, 0, 0, 0, 0, 0, 0],
    Рок: [5, 4, 3, 1, -1, -1, 1, 3, 4, 5],
    Поп: [-1, 1, 3, 4, 4, 3, 1, -1, -2, -2],
    Джаз: [4, 3, 1, 2, -1, -1, 0, 1, 3, 4],
    Классика: [5, 4, 3, 2, -1, -1, 0, 2, 3, 4],
    'Бас+': [7, 6, 5, 3, 1, 0, 0, 0, 0, 0],
    'Высокие+': [0, 0, 0, 0, 0, 1, 3, 5, 6, 7],
    Вокал: [-2, -1, 0, 2, 4, 4, 3, 1, 0, -1],
    // Под типы устройств (баз измерений для колонок нет — стартовые точки).
    'Портативная колонка': [0, 0, -1, -3, -2, 0, 1, 2, 2, 1],
    'Полочная акустика': [2, 2, 1, 0, 0, 0, 1, 1, 2, 2],
    'ТВ-динамики (речь)': [-4, -3, -1, 0, 1, 3, 3, 2, 0, -1],
    Автомобиль: [3, 3, 1, -1, -1, 0, 1, 2, 3, 2],
    'Ночной режим': [-6, -5, -3, -1, 0, 0, 0, 0, -1, -2],
  };
  // User presets live in localStorage next to the built-in ones.
  let userPresets: Record<string, number[]> = (() => {
    try {
      return JSON.parse(localStorage.getItem('eqUserPresets') ?? '{}');
    } catch {
      return {};
    }
  })();
  $: allPresets = { ...eqPresets, ...userPresets } as Record<string, number[]>;
  function onPreset(e: Event) {
    const name = (e.target as HTMLSelectElement).value;
    if (allPresets[name]) engine.setEq(allPresets[name]);
  }
  async function saveUserPreset() {
    const name = await promptModal('Название пресета:');
    if (!name?.trim()) return;
    userPresets = { ...userPresets, [name.trim()]: [...$player.equalizer] };
    localStorage.setItem('eqUserPresets', JSON.stringify(userPresets));
  }
  async function deleteUserPreset() {
    if (!currentPreset || !(currentPreset in userPresets)) return;
    if (!(await confirmModal(`Удалить пресет «${currentPreset}»?`, { ok: 'Удалить', danger: true }))) return;
    const next = { ...userPresets };
    delete next[currentPreset];
    userPresets = next;
    localStorage.setItem('eqUserPresets', JSON.stringify(userPresets));
  }
  // AutoEq: кривые коррекции под конкретные наушники (~6000 моделей на
  // сервере, база github.com/jaakkopasanen/AutoEq, MIT). Полосы совпадают
  // 1:1 (те же 31…16к), пик сдвигается в 0 — вместо преампа.
  let autoeqOpen = false;
  let autoeqQuery = '';
  let autoeqResults: { n: string; s: string; p: number; g: number[] }[] = [];
  let autoeqBusy = false;
  let autoeqSearched = false;
  async function autoeqSearch() {
    if (autoeqQuery.trim().length < 2) return;
    autoeqBusy = true;
    try {
      const r = await api.get<{ data: typeof autoeqResults }>(
        `/eq/autoeq?q=${encodeURIComponent(autoeqQuery)}`,
      );
      autoeqResults = r.data ?? [];
    } catch {
      autoeqResults = [];
    }
    autoeqSearched = true;
    autoeqBusy = false;
  }
  function autoeqApply(p: { n: string; g: number[] }) {
    const peak = Math.max(0, ...p.g);
    engine.setEq(p.g.map((g) => Math.round(Math.max(-12, Math.min(12, g - peak)))));
    autoeqOpen = false;
  }

  // Reflect the current bands against known presets (else "—" custom).
  $: currentPreset =
    Object.entries(allPresets).find(([, v]) =>
      v.every((g, i) => g === $player.equalizer[i]),
    )?.[0] ?? '';

  onMount(() => {
    // The <audio> element and engine.attach()/restoreSession() now live in
    // App.svelte (app scope) so they survive this component's remount on a
    // desktop↔mobile breakpoint switch.
    hotkeyContext.set('audio');

    const offs = [
      register('audio', 'Space', () => engine.togglePlay()),
      register('audio', 'ArrowRight', () => engine.seekBy(5)),
      register('audio', 'ArrowLeft', () => engine.seekBy(-5)),
      register('audio', 'Shift+ArrowRight', () => engine.seekBy(30)),
      register('audio', 'Shift+ArrowLeft', () => engine.seekBy(-30)),
      register('audio', 'Ctrl+ArrowRight', () => engine.next()),
      register('audio', 'Ctrl+ArrowLeft', () => engine.previous()),
      register('audio', 'ArrowUp', () => engine.changeVolume(2)),
      register('audio', 'ArrowDown', () => engine.changeVolume(-2)),
      register('audio', 'm', () => engine.toggleMute()),
      register('audio', 'l', () => engine.like()),
      register('audio', 'd', () => engine.dislike()),
      register('audio', 's', () => engine.toggleShuffle()),
      register('audio', 'r', () => engine.cycleRepeat()),
      // TV remote transport buttons (MediaSession covers OS integrations, but
      // TV browsers deliver these as key events). Registered in BOTH the audio
      // context and global, so they work from any page; the video player
      // overrides them in its own context.
      register('audio', 'MediaPlayPause', () => engine.togglePlay()),
      register('audio', 'MediaPlay', () => engine.play()),
      register('audio', 'MediaPause', () => engine.pause()),
      register('audio', 'MediaStop', () => engine.pause()),
      register('audio', 'MediaTrackNext', () => engine.next()),
      register('audio', 'MediaTrackPrevious', () => engine.previous()),
      register('audio', 'MediaFastForward', () => engine.seekBy(10)),
      register('audio', 'MediaRewind', () => engine.seekBy(-10)),
      register('global', 'MediaPlayPause', () => engine.togglePlay()),
      register('global', 'MediaPlay', () => engine.play()),
      register('global', 'MediaPause', () => engine.pause()),
      register('global', 'MediaStop', () => engine.pause()),
      register('global', 'MediaTrackNext', () => engine.next()),
      register('global', 'MediaTrackPrevious', () => engine.previous()),
    ];
    return () => {
      offs.forEach((off) => off());
      if (sleepHandle) clearTimeout(sleepHandle); // don't let a pending sleep fire after unmount
    };
  });
</script>

<footer class="player" class:mini data-testid="player">
  {#if mini}
    <div
      class="minibar"
      role="button"
      tabindex="0"
      on:click={() => dispatch('expand')}
      on:keydown={(e) => (e.key === 'Enter' || e.key === ' ') && dispatch('expand')}
    >
      {#if coverSrc && !coverErr}
        <img class="mcover" src={coverSrc} alt="" on:error={() => (coverErr = true)} />
      {:else}
        <span class="mcover ph"><Icon name={$player.radio ? 'radio' : 'music'} size={18} /></span>
      {/if}
      <div class="mnames">
        <div class="mtitle">{track?.title ?? 'Ничего не играет'}</div>
        {#if $player.radio}
          <div class="msub">{radioNow || 'Прямой эфир'}</div>
        {:else if track}
          <div class="msub">
            <ArtistLinks artists={track.artists} artistId={track.artist_id} artistName={track.artist_name} muted />
          </div>
        {/if}
      </div>
      <span class="mctrls">
        <button class="icon" title="Предыдущий" on:click|stopPropagation={() => engine.previous()}
          ><Icon name="skip-back" /></button
        >
        <button class="primary" title="Play/Pause" on:click|stopPropagation={() => engine.togglePlay()}
          ><Icon name={$player.isPlaying ? 'pause' : 'play'} /></button
        >
        <button class="icon" title="Следующий" on:click|stopPropagation={() => engine.next()}
          ><Icon name="skip-forward" /></button
        >
      </span>
    </div>
  {:else}
  <div class="meta">
    {#if track}
      <button
        class="covbtn"
        title={$player.radio && !$player.radio.viaGraph ? '' : 'Визуализация (MilkDrop)'}
        disabled={!!$player.radio && !$player.radio.viaGraph}
        on:click={() => ($player.radio && !$player.radio.viaGraph ? null : (showVis = true))}
      >
        {#if coverSrc && !coverErr}
          <img class="cover" src={coverSrc} alt="" on:error={() => (coverErr = true)} />
        {:else}
          <span class="cover ph"><Icon name={$player.radio ? 'radio' : 'music'} size={22} /></span>
        {/if}
      </button>
      <div class="names">
        {#if track.album_id}
          <a class="title" href={`#/music/albums/${track.album_id}?track=${track.id}`}>{track.title}</a>
        {:else}
          <div class="title">{track.title}</div>
        {/if}
        <div class="sub">
          {#if $player.wave}
            <span class="wavebadge"><Icon name="wave" size={12} /> Волна</span>
          {/if}
          {#if $player.radio}
            {radioNow || 'Прямой эфир'}{#if $player.radio.npAlbum} · <span class="npalbum">{$player.radio.npAlbum}</span>{/if}
          {:else}
            <ArtistLinks artists={track.artists} artistId={track.artist_id} artistName={track.artist_name} />
          {/if}
          {#if $remoteOwnerStore}<span class="remote" title="Звук играет в другой вкладке; здесь — управление"
              >· <Icon name="cast" size={13} /> в другой вкладке
              <button class="pullhere" on:click={() => engine.playHere()}>играть здесь</button></span
            >{/if}
        </div>
      </div>
      <button class="icon like" class:on={$player.liked} title="Лайк (L)" on:click={() => engine.like()}
        ><Icon name="heart" /></button
      >
      <button class="icon" title="Дизлайк (D)" on:click={() => engine.dislike()}><Icon name="thumbs-down" /></button>
    {:else}
      <div class="sub">Ничего не играет</div>
    {/if}
  </div>

  <div class="center">
    <div class="controls">
      <div class="pop">
        <button
          class="icon"
          class:on={$player.shuffleMode || $player.repeatMode !== 'off'}
          title="Порядок воспроизведения"
          on:click={() => (showOrder = !showOrder)}
        >
          <Icon name={$player.repeatMode === 'track' ? 'repeat-1' : $player.shuffleMode ? 'shuffle' : 'repeat'} />
        </button>
        {#if showOrder}
          <Menu align="center" direction="up" minWidth="170px" on:close={() => (showOrder = false)}>
            <div class="sep">Повтор</div>
            <button class:on={$player.repeatMode === 'off'} on:click={() => engine.setRepeat('off')}
              >Без повтора</button
            >
            <button class:on={$player.repeatMode === 'queue'} on:click={() => engine.setRepeat('queue')}
              >Повтор очереди</button
            >
            <button class:on={$player.repeatMode === 'track'} on:click={() => engine.setRepeat('track')}
              >Повтор трека</button
            >
            <div class="sep">Перемешивание</div>
            <button class:on={$player.shuffleMode} on:click={() => engine.toggleShuffle()}>
              {#if $player.shuffleMode}<Icon name="check" size={14} />{/if}Перемешать
            </button>
          </Menu>
        {/if}
      </div>
      <button class="icon" title="Предыдущий" on:click={() => engine.previous()}><Icon name="skip-back" /></button>
      <button class="primary play" title="Play/Pause (Space)" on:click={() => engine.togglePlay()}
        ><Icon name={$player.isPlaying ? 'pause' : 'play'} size={20} /></button
      >
      <button class="icon" title="Следующий" on:click={() => engine.next()}><Icon name="skip-forward" /></button>
      <div class="pop">
        <button
          class="icon"
          class:on={sleepEndsAt > 0}
          title={sleepEndsAt > 0 ? `Таймер сна: ~${sleepLeftMin} мин` : 'Таймер сна'}
          on:click={() => (showSleep = !showSleep)}><Icon name="timer" /></button
        >
        {#if showSleep}
          <Menu align="center" direction="up" minWidth="170px" on:close={() => (showSleep = false)}>
            <div class="sep">Пауза через</div>
            {#each [15, 30, 45, 60, 90] as m}
              <button on:click={() => setSleep(m)}>{m} мин</button>
            {/each}
            {#if sleepEndsAt > 0}
              <button class="danger" on:click={() => setSleep(0)}>Отменить (~{sleepLeftMin} мин)</button>
            {/if}
          </Menu>
        {/if}
      </div>
    </div>
    <div class="progress">
      <span>{fmtDuration($player.position)}</span>
      <input
        type="range"
        class={'scrub scrub-' + $scrubTheme}
        style={`--posf:${scrubFrac}`}
        min="0"
        max={$player.duration || 0}
        step="0.1"
        value={$player.position}
        on:input={onScrubInput}
        on:change={onSeek}
        aria-label="Прогресс"
        disabled={!track}
      />
      <span>{fmtDuration($player.duration)}</span>
    </div>
  </div>

  <div class="right">
    <!-- has_lyrics === false — текста заведомо нет; undefined (трек собран на
         клиенте, напр. из истории) — наличие неизвестно, кнопку оставляем. -->
    {#if track && !$player.radio && track.has_lyrics !== false}
      <button class="icon" title="Текст песни" on:click={openLyrics}><Icon name="text" /></button>
    {/if}
    <button class="icon" class:on={showEq} title="Эквалайзер" on:click={() => (showEq = !showEq)}
      ><Icon name="sliders" /></button
    >
    <div class="vol" on:wheel={onWheelVolume} role="group" aria-label="Громкость">
      <button class="icon" title="Mute (M)" on:click={() => engine.toggleMute()}
        ><Icon name={$player.muted ? 'volume-x' : 'volume'} /></button
      >
      <input
        type="range"
        min={VOLUME_MIN()}
        max={VOLUME_MAX()}
        step="0.1"
        value={$player.volume}
        on:input={onVolume}
        aria-label="Громкость"
      />
      <span class="volnum">{$player.volume < 1 ? $player.volume.toFixed(1) : Math.round($player.volume)}</span>
    </div>
  </div>

  {#if showEq}
    <div class="eq card" use:clickOutside={() => (showEq = false)}>
      {#if engine.audioGraphUnavailable()}
        <p class="eqwarn">Браузер этого устройства не поддерживает Web Audio —
          эквалайзер и ReplayGain-буст недоступны (кроссфейд работает).</p>
      {/if}
      <label class="preset">
        Пресет
        <select value={currentPreset} on:change={onPreset}>
          <option value="" disabled>— своё —</option>
          {#each Object.keys(eqPresets) as name}<option value={name}>{name}</option>{/each}
          {#if Object.keys(userPresets).length}
            <optgroup label="Мои">
              {#each Object.keys(userPresets) as name}<option value={name}>{name}</option>{/each}
            </optgroup>
          {/if}
        </select>
        <button class="icon" title="Сохранить текущие настройки как пресет" on:click={saveUserPreset}
          ><Icon name="plus" size={14} /></button
        >
        {#if currentPreset && currentPreset in userPresets}
          <button class="icon" title="Удалить пресет" on:click={deleteUserPreset}
            ><Icon name="trash" size={14} /></button
          >
        {/if}
      </label>
      <div class="autoeq">
        <button class="autoeqbtn" on:click={() => (autoeqOpen = !autoeqOpen)}>
          AutoEq — подбор под наушники {autoeqOpen ? '▴' : '▾'}
        </button>
        {#if autoeqOpen}
          <div class="autoeqrow">
            <input
              placeholder="Модель (например, WH-1000XM4)"
              bind:value={autoeqQuery}
              on:keydown={(e) => e.key === 'Enter' && autoeqSearch()}
            />
            <button on:click={autoeqSearch} disabled={autoeqBusy || autoeqQuery.trim().length < 2}>
              {autoeqBusy ? '…' : 'Найти'}
            </button>
          </div>
          {#if autoeqSearched && !autoeqResults.length}
            <p class="eqhint">Не нашлось — попробуйте бренд и номер модели.</p>
          {/if}
          {#if autoeqResults.length}
            <ul class="autoeqlist">
              {#each autoeqResults as r}
                <li>
                  <button on:click={() => autoeqApply(r)} title="Применить кривую">
                    {r.n} <span class="src">({r.s})</span>
                  </button>
                </li>
              {/each}
            </ul>
          {/if}
          <p class="eqhint">
            База AutoEq (MIT). После применения сохраните «+» как пресет — он появится в «Мои».
          </p>
        {/if}
      </div>
      <div class="bands">
        {#each EQ_BANDS as band, i}
          <label class="band">
            <input
              type="range"
              class="vert"
              min="-12"
              max="12"
              step="1"
              value={$player.equalizer[i]}
              on:input={(e) => onEqBand(i, e)}
              on:wheel={(e) => onEqWheel(i, e)}
              title={`${$player.equalizer[i]} dB`}
            />
            <span>{band >= 1000 ? band / 1000 + 'k' : band}</span>
          </label>
        {/each}
      </div>
    </div>
  {/if}
  {/if}
</footer>

{#if showVis}
  <Visualizer on:close={() => (showVis = false)} />
{/if}

{#if showLyrics}
  <Modal title={`Текст — ${track?.title ?? ''}`} width="560px" on:close={() => (showLyrics = false)}>
    {#if lyricsLoading}
      <p class="muted">Загрузка…</p>
    {:else if lyricsText}
      <pre class="lyrics">{lyricsText}</pre>
    {:else}
      <p class="muted">В тегах файла нет текста песни.</p>
    {/if}
  </Modal>
{/if}

<style>
  .player {
    grid-area: player;
    position: relative;
    display: grid;
    grid-template-columns: 1.2fr auto 1fr;
    align-items: center;
    gap: 1rem;
    padding: 0 1rem;
    border-top: 1px solid var(--border);
    background: var(--bg-elevated);
  }
  /* Mobile mini-bar */
  .player.mini {
    display: block;
    grid-template-columns: none;
    padding: 0;
  }
  .minibar {
    display: flex;
    align-items: center;
    gap: 0.6rem;
    width: 100%;
    padding: 0.4rem 0.6rem;
  }
  .minibar .mcover {
    width: 40px;
    height: 40px;
    border-radius: 4px;
    object-fit: cover;
    flex: 0 0 auto;
  }
  .minibar .mcover.ph {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    background: linear-gradient(
      135deg,
      color-mix(in srgb, var(--accent) 28%, var(--bg-secondary)),
      var(--bg-secondary)
    );
    color: color-mix(in srgb, var(--accent) 55%, var(--text-secondary));
  }
  .minibar .mnames {
    flex: 1;
    min-width: 0;
    text-align: left;
  }
  .minibar .mtitle {
    font-weight: 600;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    font-size: 0.9rem;
  }
  .minibar .msub {
    font-size: 0.8rem;
    color: var(--text-secondary);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .minibar .mctrls {
    display: flex;
    align-items: center;
    gap: 0.25rem;
    flex: 0 0 auto;
  }
  .meta {
    display: flex;
    align-items: center;
    gap: 0.6rem;
    min-width: 0;
  }
  .cover {
    width: 48px;
    height: 48px;
    border-radius: 4px;
    object-fit: cover;
    flex: 0 0 auto;
  }
  .cover.ph {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    background: linear-gradient(
      135deg,
      color-mix(in srgb, var(--accent) 28%, var(--bg-secondary)),
      var(--bg-secondary)
    );
    color: color-mix(in srgb, var(--accent) 55%, var(--text-secondary));
  }
  .names {
    min-width: 0;
    display: flex;
    flex-direction: column;
  }
  .title {
    font-weight: 600;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    color: var(--text-primary);
    text-decoration: none;
  }
  .sub {
    color: var(--text-secondary);
    font-size: 0.85rem;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    text-decoration: none;
  }
  .remote {
    color: var(--accent);
    margin-left: 0.3rem;
  }
  .npalbum {
    font-style: italic;
  }
  .lyrics {
    white-space: pre-wrap;
    font-family: inherit;
    font-size: var(--fs-base);
    line-height: 1.7;
    margin: 0;
    max-height: 60vh;
    overflow-y: auto;
  }
  .wavebadge {
    display: inline-flex;
    align-items: center;
    gap: 0.25rem;
    color: var(--accent);
    font-size: var(--fs-xs);
    border: 1px solid var(--accent);
    border-radius: var(--radius-pill);
    padding: 0 0.4rem;
    margin-right: 0.35rem;
  }
  a.title:hover {
    color: var(--accent);
    text-decoration: underline;
  }
  .center {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    align-items: center;
  }
  .controls {
    display: flex;
    gap: 0.4rem;
    align-items: center;
  }
  .pop {
    position: relative;
    display: inline-flex;
  }
  .progress {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    color: var(--text-secondary);
    font-size: 0.8rem;
  }
  .progress input {
    width: 360px;
  }
  .right {
    display: flex;
    align-items: center;
    gap: 0.6rem;
    justify-content: flex-end;
  }
  .vol {
    display: flex;
    align-items: center;
    gap: 0.4rem;
  }
  .vol input {
    width: 120px;
  }
  .volnum {
    width: 2.2rem;
    text-align: right;
    color: var(--text-secondary);
    font-size: 0.8rem;
  }
  .icon {
    border: none;
    background: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    padding: 0.4rem;
    min-width: 34px;
    min-height: 34px;
    color: var(--text-primary);
    border-radius: var(--radius-pill);
  }
  .icon:hover {
    background: var(--bg-secondary);
  }
  .icon.on {
    color: var(--accent);
  }
  /* Liked: fill the heart, not just tint it. */
  .icon.like.on :global(svg) {
    fill: currentColor;
  }
  .primary.play {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 40px;
    height: 40px;
    padding: 0;
    border-radius: var(--radius-pill);
  }
  @media (pointer: coarse) {
    .icon,
    .primary.play {
      min-width: 44px;
      min-height: 44px;
    }
  }
  .eq {
    position: absolute;
    right: 1rem;
    bottom: calc(var(--player-height) + 8px);
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    z-index: var(--z-menu);
    background: var(--bg-elevated);
    box-shadow: var(--shadow-2);
  }
  .eq .bands {
    display: flex;
    gap: 0.5rem;
  }
  .eq .preset {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    font-size: 0.8rem;
    color: var(--text-secondary);
  }
  .band {
    display: flex;
    flex-direction: column;
    align-items: center;
    font-size: 0.7rem;
    color: var(--text-secondary);
  }
  .band input[type='range'] {
    writing-mode: vertical-lr;
    direction: rtl;
    height: 90px;
    width: 1.2rem;
  }
  .pullhere {
    background: none;
    border: none;
    padding: 0;
    margin-left: 0.25rem;
    font-size: inherit;
    color: var(--accent);
    text-decoration: underline;
    text-underline-offset: 2px;
    cursor: pointer;
  }
  /* ── Timeline scrubber themes (Profile → Интерфейс) ──
     Canonical cross-engine range styling: the global input rule gives every
     input padding+border, so painting the bar on the INPUT background put the
     trail (padding-box) and the thumb travel (content-box) in different
     coordinate systems — the residual drift. The bar now lives on the styled
     TRACK pseudo-elements, padding/border are zeroed, and the trail length is
     halfThumb + (100% − thumb) × fraction so it ends under the thumb centre. */
  input.scrub {
    --thumb: 14px;
    --trail: calc(var(--thumb) / 2 + (100% - var(--thumb)) * var(--posf, 0));
    -webkit-appearance: none;
    appearance: none;
    height: 30px;
    padding: 0;
    border: none;
    background: transparent;
    box-sizing: border-box;
  }
  input.scrub::-webkit-slider-runnable-track {
    height: 6px;
    border-radius: var(--radius-pill);
    background:
      linear-gradient(90deg, var(--trail-a, var(--accent)), var(--trail-b, var(--accent)))
        0 / var(--trail) 100% no-repeat,
      var(--bg-secondary);
  }
  input.scrub::-moz-range-track {
    height: 6px;
    border-radius: var(--radius-pill);
    background:
      linear-gradient(90deg, var(--trail-a, var(--accent)), var(--trail-b, var(--accent)))
        0 / var(--trail) 100% no-repeat,
      var(--bg-secondary);
  }
  input.scrub::-webkit-slider-thumb {
    -webkit-appearance: none;
    appearance: none;
    width: var(--thumb);
    height: var(--thumb);
    /* WebKit aligns the thumb's TOP to the track top — recentre it. */
    margin-top: calc((6px - var(--thumb)) / 2);
    border-radius: var(--radius-pill);
    background: var(--accent);
    border: none;
    cursor: pointer;
  }
  input.scrub::-moz-range-thumb {
    width: var(--thumb);
    height: var(--thumb);
    border-radius: var(--radius-pill);
    background: var(--accent);
    border: none;
    cursor: pointer;
  }
  input.scrub::-moz-range-progress {
    background: transparent; /* the track gradient already paints the fill */
  }
  /* Уточка: сине-зелёный «пруд» позади */
  input.scrub-duck {
    --thumb: 34px;
    --trail-a: #0d9488;
    --trail-b: #38bdf8;
  }
  input.scrub-duck::-webkit-slider-thumb,
  input.scrub-duck::-moz-range-thumb {
    background: transparent url('data:image/svg+xml,%3Csvg%20xmlns%3D%22http%3A%2F%2Fwww.w3.org%2F2000%2Fsvg%22%20viewBox%3D%220%200%2024%2024%22%3E%3Cg%20transform%3D%22translate%281.95%20-1.33%29%20scale%280.85%29%22%3E%3Cellipse%20cx%3D%2210%22%20cy%3D%2213%22%20rx%3D%228%22%20ry%3D%225.5%22%20fill%3D%22%23fbbf24%22%2F%3E%3Cpath%20d%3D%22M3.5%2012%20Q7%2010%209.5%2012%20Q7%2014.5%203.5%2013.3%20Z%22%20fill%3D%22%23f59e0b%22%2F%3E%3Ccircle%20cx%3D%2215.5%22%20cy%3D%226.5%22%20r%3D%224.6%22%20fill%3D%22%23fcd34d%22%2F%3E%3Cpolygon%20points%3D%2219.6%2C5.3%2024%2C6.9%2019.6%2C8.3%22%20fill%3D%22%23f97316%22%2F%3E%3Ccircle%20cx%3D%2217%22%20cy%3D%225.5%22%20r%3D%221%22%20fill%3D%22%231f2937%22%2F%3E%3C%2Fg%3E%3C%2Fsvg%3E') center / contain no-repeat;
    border-radius: 0;
  }
  /* Ракета: красно-белый шлейф */
  input.scrub-rocket {
    --thumb: 30px;
    --trail-a: #ef4444;
    --trail-b: #fafafa;
  }
  input.scrub-rocket::-webkit-slider-thumb,
  input.scrub-rocket::-moz-range-thumb {
    background: transparent url('data:image/svg+xml,%3Csvg%20xmlns%3D%22http%3A%2F%2Fwww.w3.org%2F2000%2Fsvg%22%20viewBox%3D%220%200%2024%2024%22%3E%3Cpolygon%20points%3D%224%2C10.5%20-0.5%2C12%204%2C13.5%22%20fill%3D%22%23f59e0b%22%2F%3E%3Cpolygon%20points%3D%226.5%2C8%202.5%2C4%206.5%2C12%22%20fill%3D%22%23ef4444%22%2F%3E%3Cpolygon%20points%3D%226.5%2C16%202.5%2C20%206.5%2C12%22%20fill%3D%22%23ef4444%22%2F%3E%3Crect%20x%3D%224.5%22%20y%3D%227.5%22%20width%3D%2213%22%20height%3D%229%22%20rx%3D%224.5%22%20fill%3D%22%23e5e7eb%22%2F%3E%3Cpolygon%20points%3D%2216%2C7.5%2024%2C12%2016%2C16.5%22%20fill%3D%22%23ef4444%22%2F%3E%3Ccircle%20cx%3D%2210.5%22%20cy%3D%2212%22%20r%3D%222.6%22%20fill%3D%22%2360a5fa%22%2F%3E%3C%2Fsvg%3E') center / contain no-repeat;
    border-radius: 0;
  }
  /* Комета: золотой шлейф */
  input.scrub-comet {
    --thumb: 26px;
    --trail-a: #f59e0b;
    --trail-b: #fde68a;
  }
  input.scrub-comet::-webkit-slider-thumb,
  input.scrub-comet::-moz-range-thumb {
    background: transparent url('data:image/svg+xml,%3Csvg%20xmlns%3D%22http%3A%2F%2Fwww.w3.org%2F2000%2Fsvg%22%20viewBox%3D%220%200%2024%2024%22%3E%3Cpath%20d%3D%22M17%206.2%20L0%202.5%20Q6.5%2012%200%2021.5%20L17%2017.8%20Z%22%20fill%3D%22%23fde68a%22%2F%3E%3Cpath%20d%3D%22M15%209%20L4%207.2%20Q8%2012%204%2016.8%20L15%2015%20Z%22%20fill%3D%22%23fef3c7%22%20opacity%3D%220.9%22%2F%3E%3Ccircle%20cx%3D%2216.5%22%20cy%3D%2212%22%20r%3D%227%22%20fill%3D%22%23fbbf24%22%2F%3E%3Ccircle%20cx%3D%2214.3%22%20cy%3D%229.8%22%20r%3D%222.2%22%20fill%3D%22%23fef3c7%22%2F%3E%3C%2Fsvg%3E') center / contain no-repeat;
    border-radius: 0;
  }
  .covbtn {
    padding: 0;
    border: none;
    background: none;
    flex: 0 0 auto;
    border-radius: 4px;
    cursor: pointer;
  }
  .covbtn:disabled {
    cursor: default;
  }
  .covbtn:not(:disabled):hover .cover {
    filter: brightness(1.15);
  }
  .eqwarn {
    font-size: 0.8rem;
    color: var(--text-secondary);
    max-width: 34ch;
    margin: 0 0 0.5rem;
  }
  .autoeq {
    font-size: 0.8rem;
  }
  .autoeqbtn {
    background: none;
    border: none;
    color: var(--text-secondary);
    cursor: pointer;
    padding: 0;
    font-size: 0.8rem;
  }
  .autoeqbtn:hover {
    color: var(--text-primary);
  }
  .autoeqrow {
    display: flex;
    gap: 0.4rem;
    margin: 0.4rem 0;
  }
  .autoeqrow input {
    flex: 1;
    min-width: 0;
  }
  .autoeqlist {
    list-style: none;
    margin: 0;
    padding: 0;
    max-height: 180px;
    overflow-y: auto;
  }
  .autoeqlist button {
    background: none;
    border: none;
    color: var(--text-primary);
    cursor: pointer;
    padding: 0.25rem 0.2rem;
    width: 100%;
    text-align: left;
  }
  .autoeqlist button:hover {
    background: var(--bg-hover, rgba(255, 255, 255, 0.06));
  }
  .autoeqlist .src {
    color: var(--text-secondary);
    font-size: 0.75rem;
  }
  .eqhint {
    font-size: 0.72rem;
    color: var(--text-secondary);
    margin: 0.3rem 0 0;
    max-width: 36ch;
  }
</style>
