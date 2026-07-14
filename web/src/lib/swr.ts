// swr — «snapshot, then revalidate» для главных страниц: последний удачный
// ответ хранится в localStorage и рисуется МГНОВЕННО при заходе, свежие
// данные подтягиваются сетью и заменяют его. Контент появляется без
// ожидания сети; качество не страдает — данные всегда добегают до свежих.

const PREFIX = 'swr1:';

export async function swr<T>(
  key: string,
  load: () => Promise<T>,
  apply: (data: T) => void,
): Promise<void> {
  // 1) мгновенный снапшот (если был)
  try {
    const raw = localStorage.getItem(PREFIX + key);
    if (raw) apply(JSON.parse(raw) as T);
  } catch {
    /* повреждённый снапшот — просто ждём сеть */
  }
  // 2) сеть → применяем и сохраняем
  try {
    const fresh = await load();
    apply(fresh);
    try {
      localStorage.setItem(PREFIX + key, JSON.stringify(fresh));
    } catch {
      /* квота — не критично */
    }
  } catch {
    /* оффлайн/ошибка: остаёмся на снапшоте */
  }
}

/** Сброс всех снапшотов (на выходе из аккаунта). */
export function clearSwr(): void {
  const dead: string[] = [];
  for (let i = 0; i < localStorage.length; i++) {
    const k = localStorage.key(i);
    if (k?.startsWith(PREFIX)) dead.push(k);
  }
  dead.forEach((k) => localStorage.removeItem(k));
}
