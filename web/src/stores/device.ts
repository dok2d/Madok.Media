import { readable } from 'svelte/store';

export type Device = 'mobile' | 'tv' | 'desktop';

// Detect the device class. Explicit ?tv=1 (or a very large screen) → TV;
// narrow viewports → mobile; otherwise desktop. Recomputed on resize.
function detect(): Device {
  if (typeof window === 'undefined') return 'desktop';
  const params = new URLSearchParams(window.location.search);
  if (params.get('tv') === '1') return 'tv';
  const w = window.innerWidth;
  if (w <= 768) return 'mobile';
  // Big-screen + coarse-pointer heuristic for TVs/consoles.
  if (w >= 1920 && window.matchMedia?.('(pointer: coarse)').matches) return 'tv';
  return 'desktop';
}

export const device = readable<Device>(detect(), (set) => {
  if (typeof window === 'undefined') return;
  const update = () => set(detect());
  window.addEventListener('resize', update);
  window.addEventListener('orientationchange', update);
  return () => {
    window.removeEventListener('resize', update);
    window.removeEventListener('orientationchange', update);
  };
});
