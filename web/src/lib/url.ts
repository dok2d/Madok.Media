// Helpers to keep list sort/filter state in the hash query string so views are
// shareable (SPEC §11 acceptance: query params preserved in the URL).

export function parseQuery(qs: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const [k, v] of new URLSearchParams(qs)) out[k] = v;
  return out;
}

// buildHash merges params into a `#path?query` string, dropping empty values.
export function buildHash(path: string, params: Record<string, string | number | undefined>): string {
  const sp = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (v !== undefined && v !== '' && v !== null) sp.set(k, String(v));
  }
  const q = sp.toString();
  return '#' + path + (q ? '?' + q : '');
}
