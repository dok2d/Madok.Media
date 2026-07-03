// Player timeline scrubber theme (a Profile option, persisted locally):
// classic accent bar, or a character thumb with a themed trail behind it.
import { writable } from 'svelte/store';

export type ScrubTheme = 'classic' | 'duck' | 'rocket' | 'comet';

const KEY = 'scrubTheme';
const VALID: ScrubTheme[] = ['classic', 'duck', 'rocket', 'comet'];

function initial(): ScrubTheme {
  const v = localStorage.getItem(KEY) as ScrubTheme | null;
  return v && VALID.includes(v) ? v : 'classic';
}

export const scrubTheme = writable<ScrubTheme>(initial());

export function setScrubTheme(t: ScrubTheme) {
  scrubTheme.set(t);
  localStorage.setItem(KEY, t);
}
