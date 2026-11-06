<script lang="ts">
  import Router, { location, push } from 'svelte-spa-router';
  import { onMount } from 'svelte';
  import { routes } from './routes';
  import { user, authReady, bootstrap } from './stores/auth';
  import { theme, applyTheme } from './stores/theme';
  import { installHotkeys } from './stores/hotkeys';
  import Header from './lib/Header.svelte';
  import Sidebar from './lib/Sidebar.svelte';
  import Player from './lib/Player.svelte';
  import ModalHost from './lib/ModalHost.svelte';
  import MobileShell from './lib/mobile/MobileShell.svelte';
  import { device } from './stores/device';
  import { api } from './api/client';
  import { engine } from './audio/engine';

  // The single <audio> element lives here, at app scope, so it survives the
  // desktop↔mobile shell swap. Owning it in Player caused playback to stop/reset
  // when crossing the 768px breakpoint remounted the Player.
  let audioEl: HTMLAudioElement;

  // TV mode bumps the global font scale / control sizing via the data-tv flag.
  $: if (typeof document !== 'undefined') {
    if ($device === 'tv') document.documentElement.setAttribute('data-tv', '1');
    else document.documentElement.removeAttribute('data-tv');
  }

  const PUBLIC = ['/login', '/register'];
  function isPublic(loc: string): boolean {
    return PUBLIC.some((p) => loc === p || loc.startsWith(p + '/') || loc.startsWith(p + '?'));
  }

  // Seasonal auto-theme (Новый год / Хэллоуин / День музыки) — by date, for everyone.
  import SeasonalDecor from './lib/SeasonalDecor.svelte';
  import { activeSeason } from './lib/seasonal';
  const season = activeSeason();
  // No snow over the movie: the decor layer hides on video-watch pages
  // (routes that embed the player), staying up on grids/lists.
  $: decorHidden = /^\/video\/(items|movies|episodes)\//.test($location);

  onMount(async () => {
    applyTheme($theme);
    if (season) document.documentElement.dataset.season = season;
    installHotkeys();
    engine.attach(audioEl);
    await bootstrap();
    // Decide the cross-tab leader; only the leader owns audio & restores the
    // last session. Followers mirror the leader's live state (see crosstab.ts).
    engine.initCrosstab();
    void engine.restoreSession();
    // Last.fm web-auth callback returns to "/?lfm_state=…&token=…"; the state
    // proves this browser started the flow (the server rejects a bare token).
    const params = new URLSearchParams(window.location.search);
    const token = params.get('token');
    if (token) {
      try {
        await api.post('/users/me/lastfm/session', { token, state: params.get('lfm_state') ?? '' });
      } catch {
        /* ignore */
      }
      history.replaceState(null, '', window.location.pathname + window.location.hash);
    }
  });

  // Route guard: redirect unauthenticated users to /login, and authenticated
  // users away from the auth pages.
  $: if ($authReady) {
    if (!$user && !isPublic($location)) push('/login');
    if ($user && isPublic($location)) push('/music');
    // Admin routes require the admin role (backend also enforces 403).
    if ($user && $user.role !== 'admin' && $location.startsWith('/admin')) push('/music');
  }
</script>

{#if !$authReady}
  <div class="loading">Загрузка…</div>
{:else if isPublic($location)}
  <main class="auth-shell">
    <Router {routes} />
  </main>
{:else if $device === 'mobile'}
  <MobileShell>
    <Router {routes} />
  </MobileShell>
{:else}
  <div class="shell">
    <Header />
    <Sidebar />
    <main class="content">
      <Router {routes} />
    </main>
    <Player />
  </div>
{/if}

<audio bind:this={audioEl} data-testid="audio-element"></audio>

{#if season && !decorHidden}
  <SeasonalDecor {season} />
{/if}

<ModalHost />

<style>
  .loading {
    display: grid;
    place-items: center;
    height: 100vh;
    color: var(--text-secondary);
  }
  .auth-shell {
    display: grid;
    place-items: center;
    height: 100vh;
  }
  .shell {
    display: grid;
    grid-template-columns: var(--sidebar-width) 1fr;
    grid-template-rows: var(--header-height) 1fr var(--player-height);
    grid-template-areas:
      'sidebar header'
      'sidebar content'
      'player player';
    height: 100vh;
  }
  .content {
    grid-area: content;
    overflow-y: auto;
    padding: 1.25rem;
  }
</style>
