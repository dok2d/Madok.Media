import { writable } from 'svelte/store';
import { api } from '../api/client';
import { invalidateUserSettings } from '../lib/userSettings';

export type Theme = 'light' | 'dark' | 'system';

const KEY = 'theme';

function initial(): Theme {
  const v = localStorage.getItem(KEY);
  return v === 'light' || v === 'dark' || v === 'system' ? v : 'system';
}

export const theme = writable<Theme>(initial());

function resolve(t: Theme): 'light' | 'dark' {
  if (t === 'system') {
    return window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
  }
  return t;
}

export function applyTheme(t: Theme): void {
  document.documentElement.setAttribute('data-theme', resolve(t));
}

// React to OS theme changes while in 'system' mode.
let current: Theme = initial();
theme.subscribe((t) => {
  current = t;
  applyTheme(t);
  localStorage.setItem(KEY, t);
});
window.matchMedia('(prefers-color-scheme: dark)').addEventListener('change', () => {
  if (current === 'system') applyTheme('system');
});

// setTheme also persists to the server (best-effort).
export async function setTheme(t: Theme): Promise<void> {
  theme.set(t);
  try {
    await api.patch('/users/me/settings', { theme: t });
    invalidateUserSettings();
  } catch {
    /* offline / unauthenticated — localStorage still holds it */
  }
}
