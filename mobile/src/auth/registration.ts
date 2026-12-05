import { type Api, ApiError, call, type SessionCreated } from '@/api/client';

import type { PendingRegistration } from './storage';

export type PollOutcome =
  | { kind: 'pending' }
  | { kind: 'approved'; session: SessionCreated }
  | { kind: 'rejected' }
  /** Одобрена, но токен уже выдан при прошлом опросе (например, приложение переустановили). */
  | { kind: 'lost' }
  /** Неизвестная заявка или неверный секрет — для сервера это одно и то же. */
  | { kind: 'gone' };

export const POLL_INTERVAL_MS = 5_000;

export async function pollRegistration(api: Api, r: PendingRegistration): Promise<PollOutcome> {
  try {
    const res = await call(
      api.GET('/api/v1/auth/registrations/{registration_id}', {
        params: { path: { registration_id: r.id }, header: { 'X-Poll-Secret': r.pollSecret } },
      }),
    );
    if (res.status === 'pending') return { kind: 'pending' };
    if (res.status === 'rejected') return { kind: 'rejected' };
    return res.session?.token ? { kind: 'approved', session: res.session } : { kind: 'lost' };
  } catch (e) {
    if (e instanceof ApiError && e.code === 'not_found') return { kind: 'gone' };
    throw e;
  }
}
