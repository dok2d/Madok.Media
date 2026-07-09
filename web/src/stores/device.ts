import { readable } from 'svelte/store';

export type Device = 'mobile' | 'tv' | 'desktop';

// Detect the device class. Explicit ?tv=1 (or a very large screen) → TV;
// phones/tablets → mobile; otherwise desktop. Recomputed on resize.
//
// Телефон обязан оставаться «телефоном» в ЛЮБОЙ ориентации: раньше класс
// считался по innerWidth, и поворот в landscape (~850px > 768) переключал
// приложение на десктопную оболочку — всё дерево пересоздавалось, фуллскрин
// видеоплеера слетал, воспроизведение сбрасывалось. Поэтому для тач-устройств
// смотрим МЕНЬШУЮ сторону вьюпорта (она не меняется при повороте), а порог
// по ширине оставляем только окнам с мышью (узкое десктопное окно).
function detect(): Device {
  if (typeof window === 'undefined') return 'desktop';
  const params = new URLSearchParams(window.location.search);
  if (params.get('tv') === '1') return 'tv';
  const w = window.innerWidth;
  const coarse = window.matchMedia?.('(pointer: coarse)').matches ?? false;
  if (coarse && Math.min(w, window.innerHeight) <= 768) return 'mobile';
  if (!coarse && w <= 768) return 'mobile';
  // Big-screen + coarse-pointer heuristic for TVs/consoles.
  if (w >= 1920 && coarse) return 'tv';
  return 'desktop';
}

export const device = readable<Device>(detect(), (set) => {
  if (typeof window === 'undefined') return;
  const update = () => {
    // Под активным фуллскрином (видеоплеер) оболочку не переключаем: смена
    // класса размонтирует плеер. Пересчитаем после выхода из фуллскрина.
    if (document.fullscreenElement) return;
    set(detect());
  };
  window.addEventListener('resize', update);
  window.addEventListener('orientationchange', update);
  document.addEventListener('fullscreenchange', update);
  return () => {
    window.removeEventListener('resize', update);
    window.removeEventListener('orientationchange', update);
    document.removeEventListener('fullscreenchange', update);
  };
});
