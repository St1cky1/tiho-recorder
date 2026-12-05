import createClient, { type Client, type Middleware } from 'openapi-fetch';

import type { components, paths } from './schema';

export type Schemas = components['schemas'];
export type Me = Schemas['Me'];
export type SessionCreated = Schemas['SessionCreated'];

// Код `network` — запрос не дошёл до сервера или не дождался ответа; остальные коды — из контракта.
export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
    readonly retryAfter?: number,
  ) {
    super(message);
    this.name = 'ApiError';
  }
}

export const sessionEndCodes = new Set(['unauthenticated', 'session_expired', 'session_revoked']);

type Options = {
  baseUrl: string;
  /** Токен сеанса: только в заголовке Authorization, никогда в URL. */
  getToken: () => string | null;
  /** Сервер не принял токен (401): сеанс отозван или истёк. */
  onSessionEnded: (code: string) => void;
  timeoutMs?: number;
  fetch?: typeof globalThis.fetch;
};

export type Api = Client<paths>;

export function createApi({ baseUrl, getToken, onSessionEnded, timeoutMs = 20_000, fetch }: Options): Api {
  const baseFetch = fetch ?? globalThis.fetch;
  const client = createClient<paths>({
    baseUrl: baseUrl.replace(/\/+$/, ''),
    fetch: (request: Request) => withTimeout(baseFetch, request, timeoutMs),
  });

  const auth: Middleware = {
    onRequest({ request }) {
      const token = getToken();
      if (token) request.headers.set('Authorization', `Bearer ${token}`);
      return request;
    },
    async onResponse({ request, response }) {
      if (response.status === 401 && request.headers.has('Authorization')) {
        const code = (await errorBody(response.clone()))?.code ?? 'unauthenticated';
        onSessionEnded(code);
      }
      // Ничего не возвращаем: openapi-fetch проверяет `instanceof Response`, а ответ сетевого слоя RN её не проходит.
    },
  };
  client.use(auth);
  return client;
}

// Срок ответа соблюдается гонкой с таймером, а не только отменой: распространение AbortSignal через
// `new Request(..., { signal })` ненадёжно (в Node сигнал может собрать GC, в RN отмена не всегда доходит).
async function withTimeout(f: typeof globalThis.fetch, request: Request, ms: number): Promise<Response> {
  const ctrl = new AbortController();
  const abort = () => ctrl.abort();
  request.signal?.addEventListener('abort', abort);
  let timer: ReturnType<typeof setTimeout> | undefined;
  const deadline = new Promise<never>((_, reject) => {
    timer = setTimeout(() => {
      ctrl.abort();
      reject(new ApiError(0, 'network', 'timeout'));
    }, ms);
  });
  try {
    return await Promise.race([f(new Request(request, { signal: ctrl.signal })), deadline]);
  } finally {
    clearTimeout(timer);
    request.signal?.removeEventListener('abort', abort);
  }
}

async function errorBody(response: Response): Promise<{ code: string; message: string } | undefined> {
  try {
    const body = (await response.json()) as { error?: { code?: unknown; message?: unknown } };
    if (typeof body?.error?.code === 'string') {
      return { code: body.error.code, message: typeof body.error.message === 'string' ? body.error.message : '' };
    }
  } catch {
    // Тело не JSON (прокси, обрыв): решаем по статусу.
  }
  return undefined;
}

type Result<T> = { data?: T; error?: unknown; response: Response };

/** Ждёт ответ и превращает ошибку контракта или сети в ApiError. */
export async function call<T>(request: Promise<Result<T>>): Promise<T> {
  let result: Result<T>;
  try {
    result = await request;
  } catch (e) {
    if (e instanceof ApiError) throw e;
    // Сбой сети fetch — TypeError, наш таймаут — AbortError. Остальное — ошибка в клиенте, а не связь.
    const name = (e as { name?: unknown })?.name;
    if (e instanceof TypeError || name === 'AbortError') throw new ApiError(0, 'network', 'network');
    if (__DEV__) console.warn('api client error', e);
    throw new ApiError(0, 'client', e instanceof Error ? e.message : 'client error');
  }
  const { data, error, response } = result;
  if (response.ok) return data as T;
  const body = error as { error?: { code?: unknown; message?: unknown } } | undefined;
  const code = typeof body?.error?.code === 'string' ? body.error.code : response.status >= 500 ? 'internal' : 'http';
  const message = typeof body?.error?.message === 'string' ? body.error.message : '';
  const retry = Number(response.headers.get('Retry-After'));
  throw new ApiError(response.status, code, message, Number.isFinite(retry) && retry > 0 ? retry : undefined);
}
