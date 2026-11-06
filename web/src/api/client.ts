// Thin fetch wrapper over /api/v1: cookie auth, 401 redirect, error normalisation.

export interface APIError {
  code: string;
  message: string;
}

export class ApiError extends Error {
  code: string;
  status: number;
  constructor(status: number, code: string, message: string) {
    super(message);
    this.code = code;
    this.status = status;
  }
}

const BASE = '/api/v1';

// Registered by the auth store (which imports this module, so the dependency
// cannot point the other way): invoked on every 401 that triggers a redirect.
let unauthorizedHandler: (() => void) | null = null;
export function setUnauthorizedHandler(fn: () => void): void {
  unauthorizedHandler = fn;
}

type Options = {
  method?: string;
  body?: unknown;
  // When false, a 401 does NOT trigger a redirect (used by the auth bootstrap).
  redirectOn401?: boolean;
  query?: Record<string, string | number | boolean | undefined>;
};

function buildURL(path: string, query?: Options['query']): string {
  const url = new URL(BASE + path, window.location.origin);
  if (query) {
    for (const [k, v] of Object.entries(query)) {
      if (v !== undefined && v !== '') url.searchParams.set(k, String(v));
    }
  }
  return url.pathname + url.search;
}

export async function request<T>(path: string, opts: Options = {}): Promise<T> {
  const { method = 'GET', body, redirectOn401 = true, query } = opts;
  const headers: Record<string, string> = {};
  let payload: BodyInit | undefined;
  if (body !== undefined) {
    headers['Content-Type'] = 'application/json';
    payload = JSON.stringify(body);
  }

  const resp = await fetch(buildURL(path, query), {
    method,
    headers,
    body: payload,
    credentials: 'include',
  });

  if (resp.status === 401 && redirectOn401) {
    // Drop the stale user BEFORE redirecting: the route guard treats a
    // non-null user on /login as "logged in" and bounces back to /music, whose
    // first request 401s again — an endless loop until a hard reload.
    unauthorizedHandler?.();
    if (!window.location.hash.startsWith('#/login')) {
      window.location.hash = '#/login';
    }
    throw new ApiError(401, 'unauthorized', 'session required');
  }

  const text = await resp.text();
  let data: unknown = null;
  try {
    data = text ? JSON.parse(text) : null;
  } catch {
    // Non-JSON body (e.g. a proxy/gateway HTML 502/504). Don't let JSON.parse
    // throw a SyntaxError that masks the real HTTP status.
    if (!resp.ok) {
      throw new ApiError(resp.status, 'error', resp.statusText || 'request failed');
    }
    throw new ApiError(resp.status, 'error', 'invalid response');
  }

  if (!resp.ok) {
    const e = data as { error?: APIError } | null;
    const err: APIError = e?.error || { code: 'error', message: resp.statusText };
    throw new ApiError(resp.status, err.code, err.message);
  }
  return data as T;
}

// In-flight GET coalescing: concurrent identical GETs share one request. This
// shrinks the request burst on page load (e.g. Sidebar and Music both fetching
// /sections), so a neighbouring tab's reload is less likely to starve an audio
// stream of a connection (HTTP/1.1's per-origin limit). Safe: GETs are read-only.
const inflightGets = new Map<string, Promise<unknown>>();

export const api = {
  get: <T>(path: string, query?: Options['query'], redirectOn401 = true): Promise<T> => {
    // Key includes redirectOn401 so a non-redirecting probe (bootstrap's
    // /auth/me) is never coalesced onto a redirecting caller (or vice versa).
    const key = (redirectOn401 ? 'R ' : 'N ') + buildURL(path, query);
    const existing = inflightGets.get(key);
    if (existing) return existing as Promise<T>;
    const p = request<T>(path, { method: 'GET', query, redirectOn401 }).finally(() =>
      inflightGets.delete(key),
    );
    inflightGets.set(key, p);
    return p as Promise<T>;
  },
  post: <T>(path: string, body?: unknown) => request<T>(path, { method: 'POST', body }),
  put: <T>(path: string, body?: unknown) => request<T>(path, { method: 'PUT', body }),
  // download triggers a browser file download (attachment) for the given API path.
  download: (path: string) => {
    const a = document.createElement('a');
    a.href = BASE + path;
    a.rel = 'noopener';
    document.body.appendChild(a);
    a.click();
    a.remove();
  },
  patch: <T>(path: string, body?: unknown) => request<T>(path, { method: 'PATCH', body }),
  del: <T>(path: string) => request<T>(path, { method: 'DELETE' }),
};
