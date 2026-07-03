// Seasonal auto-themes: a light, purely client-side decoration layer that
// turns itself on for everyone by date — no settings, no server involvement.
//
//   Новый год    20 дек – 10 янв   снегопад, ёлочный акцент
//   Хэллоуин     25 окт – 1 ноя    тыквенный акцент, летучие мыши
//   День музыки  20–22 июня        (Fête de la Musique, всемирный и вне
//                                   политики — самое «наше» для медиасервера)
//
// The accent-color tweaks live in app.css under [data-season=…]; the floating
// glyph layer is SeasonalDecor.svelte. Both honour prefers-reduced-motion.

export type Season = 'newyear' | 'halloween' | 'musicday' | null;

export function activeSeason(d: Date = new Date()): Season {
  // Manual preview: localStorage.setItem('seasonOverride','newyear') + reload
  // ('halloween' | 'musicday' | 'off'; removeItem to return to the calendar).
  try {
    const o = localStorage.getItem('seasonOverride');
    if (o === 'off') return null;
    if (o === 'newyear' || o === 'halloween' || o === 'musicday') return o;
  } catch {
    /* storage unavailable */
  }
  const m = d.getMonth() + 1;
  const day = d.getDate();
  if ((m === 12 && day >= 20) || (m === 1 && day <= 10)) return 'newyear';
  if ((m === 10 && day >= 25) || (m === 11 && day === 1)) return 'halloween';
  if (m === 6 && day >= 20 && day <= 22) return 'musicday';
  return null;
}

// Floating glyphs per season (picked round-robin by the decor layer).
export const seasonGlyphs: Record<Exclude<Season, null>, string[]> = {
  newyear: ['❄', '❅', '❆'],
  halloween: ['🎃', '🦇', '👻'],
  musicday: ['♪', '♫', '♬'],
};
