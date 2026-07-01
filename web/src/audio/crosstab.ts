// Cross-tab player coordination (BroadcastChannel).
//
// Model: exactly one tab is the LEADER — it owns the <audio> element and is the
// single source of truth for playback state. Every other tab is a FOLLOWER: it
// never touches audio, mirrors the leader's state, and forwards control actions
// to the leader as commands. The leader executes them and broadcasts the new
// state, so all tabs stay in sync.
//
// Degrades gracefully: with no BroadcastChannel (old browsers) the tab is always
// leader and nothing is forwarded — i.e. today's single-tab behaviour.

import { writable } from 'svelte/store';

type Msg =
  | { type: 'hello'; from: string }
  | { type: 'welcome'; from: string; state: unknown } // leader → newcomer: current snapshot
  | { type: 'heartbeat'; from: string }
  | { type: 'command'; from: string; cmd: string; args: unknown[] }
  | { type: 'state'; from: string; state: unknown };

export interface CrosstabHandlers {
  applyCommand: (cmd: string, args: unknown[]) => void; // leader runs a forwarded command
  applyState: (state: unknown) => void; // follower mirrors the leader's state
  getSnapshot: () => unknown; // leader's current state (sent to newcomers)
  onBecomeLeader?: () => void; // promoted from follower → leader (old leader gone)
}

const CHANNEL = 'madok-player';
const HEARTBEAT_MS = 1500;
const LEADER_TIMEOUT_MS = 4500; // no heartbeat for this long → hold an election
const HELLO_WAIT_MS = 500; // wait this long for an existing leader before claiming

// A per-tab id; lower id wins ties (deterministic, so tabs converge on one leader).
const tabId = `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 8)}`;

let bc: BroadcastChannel | null = null;
let handlers: CrosstabHandlers | null = null;
let leader = true; // optimistic; init() may demote us
let established = false; // true once the hello window passed (we may greet newcomers)
let leaderId = tabId;
let lastLeaderBeat = 0;
let heartbeatTimer: ReturnType<typeof setInterval> | null = null;

export const isLeaderStore = writable(true); // for UI (e.g. "playing here" hint)

export function amLeader(): boolean {
  return leader;
}

function setLeader(v: boolean) {
  if (leader === v) return;
  leader = v;
  isLeaderStore.set(v);
  if (v) {
    startHeartbeat();
    handlers?.onBecomeLeader?.(); // took over from a departed leader — load current track
  } else {
    stopHeartbeat();
  }
}

function post(m: Msg) {
  bc?.postMessage(m);
}

function startHeartbeat() {
  if (heartbeatTimer) return;
  post({ type: 'heartbeat', from: tabId });
  heartbeatTimer = setInterval(() => post({ type: 'heartbeat', from: tabId }), HEARTBEAT_MS);
}
function stopHeartbeat() {
  if (heartbeatTimer) {
    clearInterval(heartbeatTimer);
    heartbeatTimer = null;
  }
}

function onMessage(m: Msg) {
  switch (m.type) {
    case 'hello':
      // A newcomer arrived; if we're an ESTABLISHED leader, greet it with the
      // current state. Tabs still inside their own hello window stay silent —
      // otherwise two simultaneously-opened tabs welcome (and demote) each
      // other, leaving zero leaders until the timeout election.
      if (leader && established && handlers)
        post({ type: 'welcome', from: tabId, state: handlers.getSnapshot() });
      break;
    case 'welcome':
      // An existing leader answered — become a follower and adopt its state.
      leaderId = m.from;
      lastLeaderBeat = Date.now();
      setLeader(false);
      handlers?.applyState(m.state);
      break;
    case 'heartbeat':
      if (m.from !== tabId) {
        lastLeaderBeat = Date.now();
        // Two leaders: the lower id wins; step down if the other outranks us.
        if (leader && m.from < tabId) {
          leaderId = m.from;
          setLeader(false);
        } else if (!leader) {
          leaderId = m.from;
        }
      }
      break;
    case 'command':
      // Only the leader acts on forwarded commands.
      if (leader && handlers) handlers.applyCommand(m.cmd, m.args);
      break;
    case 'state':
      // Followers mirror; ignore our own echo.
      if (!leader && m.from !== tabId) handlers?.applyState(m.state);
      break;
  }
}

// init wires up the channel and resolves once leadership is decided (leader if no
// existing leader answered within HELLO_WAIT_MS).
export function init(h: CrosstabHandlers): Promise<boolean> {
  handlers = h;
  if (typeof BroadcastChannel === 'undefined') {
    // No cross-tab support: single-tab behaviour, always leader.
    setLeader(true);
    return Promise.resolve(true);
  }
  bc = new BroadcastChannel(CHANNEL);
  bc.onmessage = (e) => onMessage(e.data as Msg);

  // Watch for a dead leader and promote ourselves if it vanished.
  setInterval(() => {
    if (!leader && Date.now() - lastLeaderBeat > LEADER_TIMEOUT_MS) {
      leaderId = tabId;
      setLeader(true);
    }
  }, 2000);

  post({ type: 'hello', from: tabId });
  return new Promise((resolve) => {
    setTimeout(() => {
      // If nobody welcomed us, we're the leader. Simultaneous openers may both
      // claim here; the lower-id heartbeat rule converges them to one.
      established = true;
      if (leader) startHeartbeat();
      resolve(leader);
    }, HELLO_WAIT_MS);
  });
}

// sendCommand forwards a control action from a follower to the leader.
export function sendCommand(cmd: string, args: unknown[]) {
  post({ type: 'command', from: tabId, cmd, args });
}

// broadcastState publishes the leader's current state to all tabs.
export function broadcastState(state: unknown) {
  if (leader) post({ type: 'state', from: tabId, state });
}
