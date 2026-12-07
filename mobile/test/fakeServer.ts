// Фейковый api для тестов: маршрутизирует запросы клиента по методу и пути, пишет журнал.
export type Handler = (req: { body: unknown; headers: Headers; url: URL }) => {
  status: number;
  body?: unknown;
  headers?: Record<string, string>;
};

export type Logged = { method: string; path: string; body: unknown; headers: Headers; url?: URL };

export function fakeServer(routes: Record<string, Handler>) {
  const log: Logged[] = [];
  const fetch = jest.fn(async (input: Request) => {
    const url = new URL(input.url);
    const key = `${input.method} ${url.pathname}`;
    const text = input.method === 'GET' || input.method === 'DELETE' ? '' : await input.text();
    const body = text ? JSON.parse(text) : undefined;
    log.push({ method: input.method, path: url.pathname, body, headers: input.headers, url });
    const handler = routes[key];
    if (!handler) return json(404, { error: { code: 'not_found', message: key } });
    const res = handler({ body, headers: input.headers, url });
    return json(res.status, res.body, res.headers);
  });
  return { fetch, log };
}

export function json(status: number, body?: unknown, headers: Record<string, string> = {}) {
  return new Response(body === undefined ? null : JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json', ...headers },
  });
}

export const me = {
  id: '00000000-0000-4000-8000-000000000001',
  display_name: 'Маша',
  role: 'user' as const,
  default_model_preset: 'fast',
  categories: ['Мысли', 'Работа', 'Личное', 'Встречи'],
  timezone: 'Europe/Berlin',
  locale: 'ru',
};
