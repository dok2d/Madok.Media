<script lang="ts">
  import { onPasteImage } from '../lib/pasteImage';
  import ImagePickModal from '../lib/ImagePickModal.svelte';
  import { onMount } from 'svelte';
  import { user, logout, bootstrap, avatarVersion } from '../stores/auth';
  import { onMount as __apkOm } from 'svelte';
  import { get } from 'svelte/store';
  import { device } from '../stores/device';

  // Кнопка APK: только Android-клиентам и только если файл выложен на сервер.
  let apkAvailable = false;
  __apkOm(() => {
    // Android-клиенты и ТВ: у многих Android TV штатный браузер (Vewd)
    // не содержит "Android" в UA — ориентируемся на детектор устройства.
    if (!/android/i.test(navigator.userAgent) && get(device) !== 'tv') return;
    void fetch('/app/madok-media.apk', { method: 'HEAD' })
      .then((r) => (apkAvailable = r.ok))
      .catch(() => {});
  });
  import { scrubTheme, setScrubTheme, type ScrubTheme } from '../stores/scrub';
  import { theme, setTheme, type Theme } from '../stores/theme';
  import { api } from '../api/client';
  import Avatar from '../lib/Avatar.svelte';
  import Icon from '../lib/Icon.svelte';
  import { alertModal } from '../lib/modal';
  import { engine } from '../audio/engine';
  import { player } from '../stores/player';

  const themes: Theme[] = ['light', 'dark', 'system'];

  // Playback settings (live via the audio engine; persisted to localStorage).
  function onPlaybackMode(e: Event) {
    engine.setPlaybackMode((e.target as HTMLSelectElement).value as 'normal' | 'gapless' | 'crossfade');
  }
  function onCrossfade(e: Event) {
    engine.setCrossfadeSeconds(Number((e.target as HTMLInputElement).value));
  }
  function onReplayGain(e: Event) {
    engine.setReplayGainMode((e.target as HTMLSelectElement).value as 'off' | 'track' | 'album');
  }

  let showPick = false;
  let avatarBusy = false;
  async function uploadAvatarFile(file: File) {
    // Some OSes report no MIME for .webp — an empty type must not reject the
    // file here; the server sniffs the real content type anyway.
    if (file.type && !file.type.startsWith('image/')) {
      await alertModal('Выберите изображение.');
      return;
    }
    if (file.size > 2 * 1024 * 1024) {
      await alertModal('Файл больше 2 МБ.');
      return;
    }
    avatarBusy = true;
    try {
      const res = await fetch('/api/v1/users/me/avatar', {
        method: 'PUT',
        credentials: 'include',
        headers: { 'Content-Type': file.type || 'application/octet-stream' },
        body: file,
      });
      if (!res.ok) throw new Error('upload failed');
      avatarVersion.update((n) => n + 1);
      await bootstrap();
    } catch {
      await alertModal('Не удалось загрузить аватар.');
    } finally {
      avatarBusy = false;
    }
  }
  async function resetAvatar() {
    avatarBusy = true;
    try {
      await api.del('/users/me/avatar');
      avatarVersion.update((n) => n + 1);
      await bootstrap();
    } finally {
      avatarBusy = false;
    }
  }

  function onThemeChange(e: Event) {
    setTheme((e.target as HTMLSelectElement).value as Theme);
  }

  let lastfm = { enabled: false, connected: false };
  async function loadLastfm() {
    try {
      lastfm = await api.get<{ enabled: boolean; connected: boolean }>('/users/me/lastfm/status');
    } catch {
      /* ignore */
    }
  }
  async function connectLastfm() {
    const res = await api.post<{ url: string }>('/users/me/lastfm/auth-url');
    window.location.href = res.url;
  }
  async function disconnectLastfm() {
    await api.del('/users/me/lastfm/session');
    await loadLastfm();
  }
  function onScrubTheme(e: Event) {
    setScrubTheme((e.target as HTMLSelectElement).value as ScrubTheme);
  }

  // Праздничное оформление: авто по календарю; «off» в seasonOverride
  // выключает его насовсем (тот же ключ используется и для превью тем).
  let seasonalOn = localStorage.getItem('seasonOverride') !== 'off';
  function onSeasonal(e: Event) {
    seasonalOn = (e.target as HTMLInputElement).checked;
    if (seasonalOn) localStorage.removeItem('seasonOverride');
    else localStorage.setItem('seasonOverride', 'off');
    location.reload(); // слой декора рендерится при старте приложения
  }

  onMount(() => {
    void loadLastfm();
    // Ctrl+V со скопированной картинкой = загрузка аватара.
    return onPasteImage((f) => void uploadAvatarFile(f), {
      confirm: 'Установить изображение из буфера как аватар?',
    });
  });
</script>

{#if $user}
  <div class="hero">
    <Avatar userId={$user.id} username={$user.username} hasAvatar={$user.has_avatar} size={96} />
    <div class="whoinfo">
      <span class="uname">{$user.username}</span>
      <span class="badge" class:admin={$user.role === 'admin'}>
        {$user.role === 'admin' ? 'администратор' : 'пользователь'}
      </span>
      <div class="avbtns">
        <button on:click={() => (showPick = true)} disabled={avatarBusy}>Загрузить фото</button>
        {#if $user.has_avatar}
          <button on:click={resetAvatar} disabled={avatarBusy}>Сбросить</button>
        {/if}
        <a class="histlink" href="#/history"><Icon name="timer" size={14} /> История прослушиваний</a>
        <a class="histlink" href="#/dislikes/tracks"><Icon name="thumbs-down" size={14} /> Дизлайкнутое</a>
      </div>
    </div>
    {#if apkAvailable}
      <a class="apk" href="/app/madok-media.apk" download>
        Скачать приложение для Android
      </a>
    {/if}
    <button class="out" on:click={logout}>Выйти</button>
  </div>
{/if}

<div class="sheet">
  <section>
    <h2><Icon name="settings" size={16} /> Интерфейс</h2>
    <div class="grid2">
      <label>
        <span class="lbl">Тема</span>
        <select value={$theme} on:change={onThemeChange}>
          <option value="light">Светлая</option>
          <option value="dark">Тёмная</option>
          <option value="system">Как в системе</option>
        </select>
      </label>
      <label class="check">
        <input type="checkbox" checked={seasonalOn} on:change={onSeasonal} />
        <span>Праздничное оформление (Новый год, Хэллоуин, День музыки — по календарю)</span>
      </label>
      <label>
        <span class="lbl">Бегунок таймлайна</span>
        <select value={$scrubTheme} on:change={onScrubTheme}>
          <option value="classic">Классический</option>
          <option value="duck">🦆 Уточка — пруд за ней</option>
          <option value="rocket">🚀 Ракета — красно-белый шлейф</option>
          <option value="comet">☄️ Комета — золотой шлейф</option>
        </select>
      </label>
    </div>
  </section>

  <section>
    <h2><Icon name="music" size={16} /> Воспроизведение</h2>
    <div class="grid2">
      <label>
        <span class="lbl">Режим перехода</span>
        <select value={$player.playbackMode} on:change={onPlaybackMode}>
          <option value="normal">Обычный (пауза между треками)</option>
          <option value="gapless">Без пауз (gapless)</option>
          <option value="crossfade">Кроссфейд</option>
        </select>
      </label>
      {#if $player.playbackMode === 'crossfade'}
        <label>
          <span class="lbl">Кроссфейд: {$player.crossfadeSeconds} с</span>
          <input type="range" min="1" max="12" step="1" value={$player.crossfadeSeconds} on:input={onCrossfade} />
        </label>
      {/if}
      <label>
        <span class="lbl">ReplayGain (нормализация громкости)</span>
        <select value={$player.replayGainMode} on:change={onReplayGain}>
          <option value="off">Выключено</option>
          <option value="track">По треку</option>
          <option value="album">По альбому</option>
        </select>
      </label>
      <label class="check">
        <input
          type="checkbox"
          checked={$player.autoPlaySimilar}
          on:change={(e) => engine.setAutoPlaySimilar(e.currentTarget.checked)}
        />
        <span>
          <span class="lbl big">Продолжать похожим</span>
          <span class="hint muted">Когда альбом или плейлист закончится — плавно перейти в волну с похожими треками.</span>
        </span>
      </label>
    </div>
  </section>

  <section>
    <h2><Icon name="cast" size={16} /> Last.fm</h2>
    {#if !lastfm.enabled}
      <p class="muted">
        Скробблинг не настроен на сервере. Задайте <code>LASTFM_API_KEY</code> и
        <code>LASTFM_API_SECRET</code> в <code>containers/.env</code> и перезапустите сервис.
      </p>
    {:else if lastfm.connected}
      <p class="lfmstate on"><Icon name="check" size={14} /> Подключено — прослушивания скробблятся.</p>
      <div><button on:click={disconnectLastfm}>Отключить</button></div>
    {:else}
      <p class="muted">Подключите аккаунт, чтобы отправлять скроблы.</p>
      <div><button class="primary" on:click={connectLastfm}>Подключить Last.fm</button></div>
    {/if}
  </section>
</div>

{#if showPick}
  <ImagePickModal
    title="Аватар"
    on:close={() => (showPick = false)}
    on:pick={(e) => {
      showPick = false;
      void uploadAvatarFile(e.detail);
    }}
  />
{/if}

<style>
  /* Full-bleed hero strip instead of a floating island. */
  .hero {
    display: flex;
    gap: var(--space-4);
    align-items: center;
    padding: var(--space-5);
    margin: calc(-1 * var(--space-4)) 0 var(--space-5);
    border-radius: var(--radius-md);
    background: linear-gradient(135deg, color-mix(in srgb, var(--accent) 18%, var(--bg-elevated)), var(--bg-elevated));
    border: 1px solid var(--border);
    box-shadow: var(--shadow-1);
  }
  .whoinfo {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
    min-width: 0;
    flex: 1;
  }
  .uname {
    font-size: var(--fs-xl);
    font-weight: var(--weight-semibold);
    line-height: var(--leading-tight);
  }
  .badge {
    align-self: flex-start;
    font-size: var(--fs-xs);
    color: var(--text-secondary);
    background: var(--bg-secondary);
    border: 1px solid var(--border);
    padding: 0.1rem 0.5rem;
    border-radius: var(--radius-pill);
  }
  .badge.admin {
    color: var(--accent);
    border-color: var(--accent);
    background: color-mix(in srgb, var(--accent) 12%, transparent);
  }
  .avbtns {
    display: flex;
    gap: var(--space-2);
    margin-top: var(--space-2);
    flex-wrap: wrap;
    align-items: center;
  }
  .histlink {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    font-size: var(--fs-sm);
  }
  .out {
    flex: 0 0 auto;
    color: var(--danger);
    align-self: flex-start;
  }

  /* One continuous sheet with section separators — no more card islands. */
  .sheet {
    max-width: 860px;
    background: var(--bg-elevated);
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    box-shadow: var(--shadow-1);
    overflow: hidden;
  }
  .sheet section {
    padding: var(--space-5);
  }
  .sheet section + section {
    border-top: 1px solid var(--border);
  }
  .sheet h2 {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    font-size: var(--fs-base);
    margin: 0 0 var(--space-4);
    color: var(--text-primary);
  }
  /* Section icon sits in a soft accent chip — the options read as tidy blocks. */
  .sheet h2 :global(svg) {
    box-sizing: content-box;
    padding: 6px;
    border-radius: var(--radius-sm);
    background: color-mix(in srgb, var(--accent) 14%, transparent);
    color: var(--accent);
  }
  .sheet section {
    transition: background 0.15s ease;
  }
  .sheet section:hover {
    background: color-mix(in srgb, var(--accent) 3%, transparent);
  }
  .grid2 {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(280px, 1fr));
    gap: var(--space-4) var(--space-6);
    align-items: start;
  }
  label:not(.check) {
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
  }
  .lbl {
    font-size: var(--fs-sm);
    color: var(--text-secondary);
  }
  .lbl.big {
    color: var(--text-primary);
    font-weight: var(--weight-semibold);
    display: block;
  }
  label.check {
    display: flex;
    gap: var(--space-3);
    align-items: flex-start;
    cursor: pointer;
  }
  label.check input {
    margin-top: 0.2rem;
    width: 1.1rem;
    height: 1.1rem;
  }
  .hint {
    display: block;
    font-size: var(--fs-xs);
    margin-top: 0.15rem;
    max-width: 420px;
  }
  .lfmstate.on {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    color: var(--success);
    margin: 0 0 var(--space-3);
  }
  @media (max-width: 640px) {
    .hero {
      flex-direction: column;
      align-items: flex-start;
    }
    .out {
      align-self: flex-end;
    }
  }
  .apk {
    display: inline-block;
    margin-right: var(--space-3);
    padding: 0.45rem 0.9rem;
    border: 1px solid var(--accent);
    border-radius: var(--radius-md);
    color: var(--accent);
  }
</style>