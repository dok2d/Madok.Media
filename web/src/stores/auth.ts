import { clearSwr } from '../lib/swr';
import { writable } from 'svelte/store';
import { api, setUnauthorizedHandler } from '../api/client';
import type { User } from '../api/types';

export const user = writable<User | null>(null);
export const authReady = writable(false);

// An expired/revoked session: forget the user (so the route guard lets the
// login page render) and the account-scoped page snapshots.
setUnauthorizedHandler(() => {
  clearSwr();
  user.set(null);
});
// Bumped after an avatar upload/removal so <img> URLs bust the browser cache.
export const avatarVersion = writable(0);

interface AuthResponse {
  user: User;
  token: string;
}

// bootstrap loads the current user once at startup (no redirect on 401).
export async function bootstrap(): Promise<void> {
  try {
    const me = await api.get<User>('/auth/me', undefined, false);
    user.set(me);
  } catch {
    user.set(null);
  } finally {
    authReady.set(true);
  }
}

export async function login(username: string, password: string): Promise<void> {
  const res = await api.post<AuthResponse>('/auth/login', { username, password });
  user.set(res.user);
}

export async function register(invite_code: string, username: string, password: string): Promise<void> {
  const res = await api.post<AuthResponse>('/auth/register', { invite_code, username, password });
  user.set(res.user);
}

export async function logout(): Promise<void> {
  // Снапшоты главных страниц принадлежат аккаунту — чистим при выходе.
  clearSwr();
  try {
    await api.post('/auth/logout');
  } finally {
    user.set(null);
    window.location.hash = '#/login';
  }
}
