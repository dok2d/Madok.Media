// Cross-tab playback coordination (BroadcastChannel), v2.
//
// Model: OWNERSHIP FOLLOWS THE GESTURE. There is no elected leader. The tab
// where the user last acted owns the audio and broadcasts state; other tabs
// mirror it. TRANSPORT actions (play/pause/next/seek) are never forwarded —
// in a non-owner tab they ADOPT playback locally (see engine.adoptIfRemote):
// a timestamped takeover silences the previous owner and the action runs as a
// plain local one. Only data mutations that cannot start audio (queue edits,
// likes, volume/EQ/modes) still travel as commands to the owner; the owner
// additionally refuses transport commands outright (engine.remoteDeny).
//
// Why not an elected leader (the previous model): elections ran on heartbeat
// timers that browsers throttle in background tabs, producing false
// re-elections, twin leaders and play commands executed in a tab the user
// wasn't looking at. Ownership-by-gesture has no elections at all — the only
// race (two tabs claiming simultaneously) resolves by the claim timestamp
// (the latest gesture wins; tab id breaks exact ties deterministically).
//
// Owner death: a clean close posts `bye` (pagehide). A killed process is
// caught by a lazy heartbeat — 5 s beats checked against a 65 s timeout, wide
// enough to survive Chrome's once-a-minute intensive throttling of a paused
// background tab. The timeout only clears the "playing elsewhere" hint; it
// never auto-starts audio anywhere (autoplay needs a gesture anyway).
//
// Degrades gracefully: without BroadcastChannel nothing is forwarded and the
// tab behaves exactly like a single-tab player.

import { writable } from 'svelte/store';

type Msg =
  | { type: 'hello'; from: string } // newcomer asks: does anyone own audio?
  | { type: 'welcome'; from: string; state: unknown } // owner → newcomer: snapshot
  | { type: 'takeover'; from: string; ts: number } // gesture claim: I own audio now
  | { type: 'state'; from: string; state: unknown } // owner → all: live state
  | { type: 'command'; from: string; cmd: string; args: unknown[] } // non-owner → owner
  | { type: 'bye'; from: string }; // owner is closing

export interface CrosstabHandlers {
  applyCommand: (cmd: string, args: unknown[]) => void; // owner runs a forwarded command
  applyState: (state: unknown) => void; // non-owner mirrors the owner's state
  getSnapshot: () => unknown; // owner's current state (sent to newcomers)
  onTakenOver?: () => void; // we owned audio; another tab claimed it — go quiet
  onOwnerGone?: () => void; // the remote owner left — prep local resume (paused)
}

const CHANNEL = 'madok-player';
const HEARTBEAT_MS = 5000;
const OWNER_TIMEOUT_MS = 65_000; // survives 1/min background-timer throttling

const tabId = `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 8)}`;

let bc: BroadcastChannel | null = null;
let handlers: CrosstabHandlers | null = null;

// 'me' | 'other' | null — who currently owns the audio, as far as we know.
let owner: 'me' | 'other' | null = null;
let myClaimTs = 0;
let ownerId = ''; // tab id of the remote owner (tie-break + bye matching)
let lastOwnerBeat = 0;

// true → sound lives in another tab (UI hint + command forwarding).
export const remoteOwnerStore = writable(false);

export function amOwner(): boolean {
  return owner === 'me';
}
export function hasRemoteOwner(): boolean {
  return owner === 'other';
}

function setOwner(v: 'me' | 'other' | null) {
  owner = v;
  remoteOwnerStore.set(v === 'other');
}

function post(m: Msg) {
  bc?.postMessage(m);
}

// The owner's regular state broadcasts double as heartbeats; this timer only
// covers a PAUSED owner that broadcasts nothing for minutes.
let lastStateSent = 0;
function ownerHeartbeat() {
  if (owner === 'me' && handlers && Date.now() - lastStateSent >= HEARTBEAT_MS)
    post({ type: 'state', from: tabId, state: handlers.getSnapshot() });
}

function onMessage(m: Msg) {
  if (m.from === tabId) return;
  switch (m.type) {
    case 'hello':
      if (owner === 'me' && handlers) post({ type: 'welcome', from: tabId, state: handlers.getSnapshot() });
      break;
    case 'welcome':
      ownerId = m.from;
      lastOwnerBeat = Date.now();
      if (owner !== 'me') {
        setOwner('other');
        handlers?.applyState(m.state);
      }
      break;
    case 'takeover': {
      lastOwnerBeat = Date.now();
      // Later gesture wins; identical timestamps break on tab id.
      const theyWin = m.ts > myClaimTs || (m.ts === myClaimTs && m.from > tabId);
      if (owner === 'me' && theyWin) {
        setOwner('other');
        ownerId = m.from;
        handlers?.onTakenOver?.();
      } else if (owner !== 'me') {
        setOwner('other');
        ownerId = m.from;
      }
      break;
    }
    case 'state':
      lastOwnerBeat = Date.now();
      if (owner !== 'me') {
        if (owner !== 'other') setOwner('other');
        ownerId = m.from;
        handlers?.applyState(m.state);
      }
      break;
    case 'command':
      if (owner === 'me' && handlers) handlers.applyCommand(m.cmd, m.args);
      break;
    case 'bye':
      if (owner === 'other' && m.from === ownerId) {
        setOwner(null);
        handlers?.onOwnerGone?.();
      }
      break;
  }
}

// init wires the channel. Synchronous: no hello window, no wait — if an owner
// exists it answers `hello` with a welcome snapshot that simply applies when
// it arrives; until then the tab behaves as if no one is playing.
export function init(h: CrosstabHandlers): void {
  handlers = h;
  if (typeof BroadcastChannel === 'undefined') return;
  bc = new BroadcastChannel(CHANNEL);
  bc.onmessage = (e) => onMessage(e.data as Msg);

  // Stale-owner sweep: UI-only (clears the hint, re-enables local controls).
  setInterval(() => {
    if (owner === 'other' && Date.now() - lastOwnerBeat > OWNER_TIMEOUT_MS) {
      setOwner(null);
      handlers?.onOwnerGone?.();
    }
  }, HEARTBEAT_MS);

  window.addEventListener('pagehide', () => {
    if (owner === 'me') post({ type: 'bye', from: tabId });
  });

  post({ type: 'hello', from: tabId });
}

// claimOwnership marks THIS tab as the audio owner (call on any gesture that
// starts local playback). Idempotent; broadcasts a takeover so the previous
// owner goes quiet.
export function claimOwnership(): void {
  myClaimTs = Date.now();
  if (owner !== 'me') setOwner('me');
  post({ type: 'takeover', from: tabId, ts: myClaimTs });
}

// sendCommand forwards a control action to the remote owner.
export function sendCommand(cmd: string, args: unknown[]) {
  post({ type: 'command', from: tabId, cmd, args });
}

// broadcastState publishes the owner's state to the other tabs.
export function broadcastState(state: unknown) {
  if (owner !== 'me') return;
  lastStateSent = Date.now();
  post({ type: 'state', from: tabId, state });
}

// Paused-owner keepalive: the engine broadcasts state on every change, so this
// fires only when nothing has been sent for a full heartbeat interval.
setInterval(ownerHeartbeat, HEARTBEAT_MS);
