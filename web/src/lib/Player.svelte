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


  function onSeek(e: Event) {
    engine.seek(Number((e.target as HTMLInputElement).value));
  }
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
      {#if coverSrc && !coverErr}
        <img class="cover" src={coverSrc} alt="" on:error={() => (coverErr = true)} />
      {:else}
        <span class="cover ph"><Icon name={$player.radio ? 'radio' : 'music'} size={22} /></span>
      {/if}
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
        style={`--pos:${$player.duration ? Math.min(100, ($player.position / $player.duration) * 100) : 0}%`}
        min="0"
        max={$player.duration || 0}
        step="0.1"
        value={$player.position}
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
     The filled part is painted as a themed "trail" sized by --pos; the thumb
     is a character emoji rendered via an SVG data URI. */
  input.scrub {
    -webkit-appearance: none;
    appearance: none;
    height: 6px;
    border-radius: var(--radius-pill);
    background:
      linear-gradient(90deg, var(--trail-a, var(--accent)), var(--trail-b, var(--accent))) 0 / var(--pos, 0%) 100% no-repeat,
      var(--bg-secondary);
  }
  input.scrub::-webkit-slider-thumb {
    -webkit-appearance: none;
    appearance: none;
    width: 14px;
    height: 14px;
    border-radius: var(--radius-pill);
    background: var(--accent);
    border: none;
    cursor: pointer;
  }
  input.scrub::-moz-range-thumb {
    width: 14px;
    height: 14px;
    border-radius: var(--radius-pill);
    background: var(--accent);
    border: none;
    cursor: pointer;
  }
  input.scrub::-moz-range-progress {
    background: transparent; /* the gradient layer already paints the fill */
  }
  /* 🦆 пруд: сине-зелёный шлейф */
  input.scrub-duck {
    --trail-a: #0d9488;
    --trail-b: #38bdf8;
  }
  input.scrub-duck::-webkit-slider-thumb,
  input.scrub-duck::-moz-range-thumb {
    width: 24px;
    height: 24px;
    background: transparent
      url('data:image/svg+xml;utf8,<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24"><text y="19" font-size="18">🦆</text></svg>')
      center / contain no-repeat;
    border-radius: 0;
  }
  /* 🚀 ракета: красно-белый шлейф */
  input.scrub-rocket {
    --trail-a: #ef4444;
    --trail-b: #fafafa;
  }
  input.scrub-rocket::-webkit-slider-thumb,
  input.scrub-rocket::-moz-range-thumb {
    width: 24px;
    height: 24px;
    background: transparent
      url('data:image/svg+xml;utf8,<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24"><text y="19" font-size="18">🚀</text></svg>')
      center / contain no-repeat;
    border-radius: 0;
  }
  /* ☄️ комета: золотой шлейф */
  input.scrub-comet {
    --trail-a: #f59e0b;
    --trail-b: #fde68a;
  }
  input.scrub-comet::-webkit-slider-thumb,
  input.scrub-comet::-moz-range-thumb {
    width: 24px;
    height: 24px;
    background: transparent
      url('data:image/svg+xml;utf8,<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24"><text y="19" font-size="18">☄️</text></svg>')
      center / contain no-repeat;
    border-radius: 0;
  }
</style>
