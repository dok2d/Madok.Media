// totalKeeper caches a paginated list's total across page changes so the
// backend runs its (often expensive) count(*) only when the FILTERS change:
// while paging we send count=no and the endpoint answers total=-1 ("keep
// yours"). Usage:
//
//   const tk = totalKeeper();
//   const key = JSON.stringify([q, sort, ...]);          // everything except page
//   const res = await api.get('/things', { ...params, ...tk.countParam(key) });
//   total = tk.absorb(key, res.total);
export function totalKeeper() {
  let key = '';
  let total = 0;
  return {
    countParam(filterKey: string): Record<string, string> {
      return filterKey === key && total > 0 ? { count: 'no' } : {};
    },
    absorb(filterKey: string, resTotal: number | undefined | null): number {
      key = filterKey;
      if ((resTotal ?? -1) >= 0) total = resTotal as number;
      return total;
    },
  };
}
