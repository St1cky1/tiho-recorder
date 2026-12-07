import { createApi } from '@/api/client';
import type { PartSender } from '@/upload/engine';
import type { QueueStore } from '@/upload/queue';
import type { QueueItem } from '@/upload/types';

import { json } from './fakeServer';

export const PART = 5 << 20;

type FakeUpload = {
  id: string;
  key: string;
  bytes: number;
  status: 'open' | 'completed' | 'aborted';
  received: Map<number, number>; // номер части → байт
  recordingId?: string;
  sha256?: string;
};

/**
 * Фейковый api загрузок по правилам контракта: Idempotency-Key, части по 5 МиБ, complete сверяет части,
 * дубль по sha256, истекшие и отменённые загрузки. Плюс «S3», куда PartSender кладёт части.
 */
export class FakeUploads {
  uploads = new Map<string, FakeUpload>();
  byKey = new Map<string, string>();
  log: string[] = [];
  /** Ответ на следующие N запросов к api — сбой сети (throw). */
  networkDownFor = 0;
  /** sha256, для которых у пользователя уже есть запись. */
  existing = new Map<string, string>();
  nextStatus: number | null = null;
  private seq = 0;

  fetch = async (req: Request): Promise<Response> => {
    const url = new URL(req.url);
    const path = url.pathname;
    this.log.push(`${req.method} ${path.replace(/[0-9a-f-]{36}/g, ':id')}`);
    if (this.networkDownFor > 0) {
      this.networkDownFor--;
      throw new TypeError('Network request failed');
    }
    if (this.nextStatus) {
      const s = this.nextStatus;
      this.nextStatus = null;
      return json(s, {
        error: { code: s === 413 ? 'file_too_large' : s === 401 ? 'session_revoked' : 'internal', message: 'x' },
      });
    }
    const m = /^\/api\/v1\/uploads(?:\/([^/]+))?(\/complete)?$/.exec(path);
    if (!m) return json(404, { error: { code: 'not_found', message: path } });
    const [, id, complete] = m;

    if (req.method === 'POST' && !id) {
      const key = req.headers.get('Idempotency-Key')!;
      const body = JSON.parse(await req.text());
      const known = this.byKey.get(key);
      if (known) return json(200, this.view(this.uploads.get(known)!));
      const dup = body.sha256 && this.existing.get(body.sha256);
      const up: FakeUpload = {
        id: this.uuid(),
        key,
        bytes: body.bytes,
        status: dup ? 'completed' : 'open',
        received: new Map(),
        recordingId: dup || undefined,
        sha256: body.sha256,
      };
      this.uploads.set(up.id, up);
      this.byKey.set(key, up.id);
      return json(dup ? 200 : 201, { ...this.view(up), duplicate: !!dup });
    }
    const up = id ? this.uploads.get(id) : undefined;
    if (!up) return json(404, { error: { code: 'not_found', message: 'x' } });
    if (req.method === 'GET') return json(200, this.view(up));
    if (req.method === 'DELETE') {
      up.status = 'aborted';
      return new Response(null, { status: 204 });
    }
    if (req.method === 'POST' && complete) {
      if (up.status === 'completed') return json(200, this.view(up));
      if (up.status === 'aborted') return json(409, { error: { code: 'upload_closed', message: 'x' } });
      const total = Math.ceil(up.bytes / PART);
      let sum = 0;
      for (const n of up.received.values()) sum += n;
      if (up.received.size !== total || sum !== up.bytes)
        return json(409, { error: { code: 'upload_incomplete', message: 'x' } });
      up.status = 'completed';
      up.recordingId = this.uuid();
      if (up.sha256) this.existing.set(up.sha256, up.recordingId);
      return json(201, this.view(up));
    }
    return json(405, { error: { code: 'method_not_allowed', message: 'x' } });
  };

  api() {
    return createApi({
      baseUrl: 'http://api',
      getToken: () => 'tok',
      onSessionEnded: () => undefined,
      fetch: this.fetch as unknown as typeof fetch,
    });
  }

  /** «S3»: PUT части по URL вида s3://<upload>/<part>?exp=<0|1>. */
  sender(
    opts: { failNetwork?: number; expiredOnce?: boolean; missing?: boolean } = {},
  ): PartSender & { puts: string[] } {
    let failNetwork = opts.failNetwork ?? 0;
    let expired = opts.expiredOnce ?? false;
    const puts: string[] = [];
    return {
      puts,
      exists: () => !opts.missing,
      putPart: async (_item, offset, length, url) => {
        const m = /^s3:\/\/([^/]+)\/(\d+)$/.exec(url)!;
        const up = this.uploads.get(m[1]!)!;
        const n = Number(m[2]);
        if (failNetwork > 0) {
          failNetwork--;
          throw new TypeError('Network request failed');
        }
        if (expired) {
          expired = false;
          return 403;
        }
        if (offset !== (n - 1) * PART) throw new Error(`bad offset ${offset} for part ${n}`);
        puts.push(`${n}:${length}`);
        up.received.set(n, length);
        return 200;
      },
    };
  }

  private view(up: FakeUpload) {
    const total = Math.ceil(up.bytes / PART);
    return {
      id: up.id,
      status: up.status,
      bytes: up.bytes,
      part_size: PART,
      expires_at: '2026-12-08T00:00:00Z',
      duplicate: false,
      parts:
        up.status === 'open'
          ? Array.from({ length: total }, (_, i) => ({
              number: i + 1,
              url: `s3://${up.id}/${i + 1}`,
              uploaded: up.received.has(i + 1),
            }))
          : undefined,
      recording: up.recordingId ? { id: up.recordingId } : null,
    };
  }

  private uuid() {
    return `00000000-0000-4000-8000-${String(++this.seq).padStart(12, '0')}`;
  }
}

export class MemoryStore implements QueueStore {
  items = new Map<string, QueueItem>();
  removed: string[] = [];
  async list() {
    return [...this.items.values()].map((i) => ({ ...i }));
  }
  async save(item: QueueItem) {
    this.items.set(item.id, { ...item });
  }
  async remove(item: QueueItem) {
    this.items.delete(item.id);
    this.removed.push(item.id);
  }
}

let keySeq = 0;
export const newKey = () => `10000000-0000-4000-8000-${String(++keySeq).padStart(12, '0')}`;

export function item(over: Partial<QueueItem> = {}): QueueItem {
  return {
    id: over.id ?? 'rec-1',
    userId: 'user-1',
    idempotencyKey: newKey(),
    file: 'audio.m4a',
    filename: 'Тихо 2026-12-07 10-00.m4a',
    contentType: 'audio/mp4',
    bytes: 12 << 20, // 3 части: 5 + 5 + 2 МиБ
    recordedAt: '2026-12-07T09:00:00Z',
    source: 'app_recording',
    createdAt: '2026-12-07T09:00:05Z',
    status: 'queued',
    attempts: 0,
    ...over,
  };
}
