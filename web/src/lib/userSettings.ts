// Cached user settings. Every video detail page needs audio_lang_priority;
// before this cache each navigation (including episode auto-advance) issued a
// fresh GET /users/me/settings after the main request.
import { api } from '../api/client';

interface UserSettings {
  audio_lang_priority?: string[];
  [k: string]: unknown;
}

let cached: UserSettings | null = null;
let fetchedAt = 0;
const TTL_MS = 5 * 60_000;

export async function getUserSettings(): Promise<UserSettings> {
  const now = Date.now();
  if (!cached || now - fetchedAt > TTL_MS) {
    try {
      const s = await api.get<{ settings: UserSettings }>('/users/me/settings');
      cached = s.settings ?? {};
      fetchedAt = now;
    } catch {
      /* keep the previous value (or empty defaults) on transient errors */
      cached = cached ?? {};
    }
  }
  return cached;
}

export async function getAudioLangPriority(): Promise<string[]> {
  const s = await getUserSettings();
  return (s.audio_lang_priority as string[] | undefined) ?? ['en'];
}

// Call after PATCHing settings so the next read refetches.
export function invalidateUserSettings(): void {
  cached = null;
  fetchedAt = 0;
}
