import { type Api, ApiError, call, type Schemas } from '@/api/client';

import type { QueueItem } from './types';

type Upload = Schemas['Upload'];

/** Отправка байтов части по подписанному URL (без Authorization). Возвращает HTTP-статус S3. */
export interface PartSender {
  exists(item: QueueItem): boolean;
  putPart(item: QueueItem, offset: number, length: number, url: string): Promise<number>;
}

export type EngineDeps = {
  api: Api;
  parts: PartSender;
  newKey: () => string;
  /** Сохранить состояние записи на диске: после обрыва продолжим с этого места. */
  save: (item: QueueItem) => Promise<void>;
  onProgress?: (item: QueueItem) => void;
};

export type Sent = { recordingId: string | null; duplicate: boolean };

// Сколько раз за один заход можно получить свежие URL, начать заново или догрузить после upload_incomplete.
const MAX_ROUNDS = 4;

/**
 * Отправляет запись: POST /uploads → PUT недостающих частей → complete. После обрыва продолжает ту же загрузку
 * (GET /uploads/{id} отдаёт принятые части и свежие URL). Истекшая или отменённая загрузка начинается заново
 * с новым Idempotency-Key. Ошибки — ApiError; решать, повторять ли, будет очередь.
 */
export async function uploadItem(item: QueueItem, d: EngineDeps): Promise<Sent> {
  if (!d.parts.exists(item)) throw new ApiError(0, 'file_missing', 'file missing');

  let up = item.uploadId ? await refresh(item, d) : await create(item, d);
  for (let round = 0; round < MAX_ROUNDS; round++) {
    if (up.status === 'completed') return sent(up);
    if (up.status === 'aborted') {
      up = await restart(item, d);
      continue;
    }

    const parts = up.parts ?? [];
    const pending = parts.filter((p) => !p.uploaded);
    item.partSize = up.part_size;
    item.partsTotal = Math.max(1, Math.ceil(item.bytes / up.part_size));
    item.partsDone = item.partsTotal - pending.length;
    await d.save(item);
    d.onProgress?.(item);

    let expired = false;
    for (const p of pending) {
      const offset = (p.number - 1) * up.part_size;
      const length = Math.min(up.part_size, item.bytes - offset);
      let status: number;
      try {
        status = await d.parts.putPart(item, offset, length, p.url);
      } catch {
        throw new ApiError(0, 'network', 'part upload failed'); // обрыв или ошибка нативной отправки — повторим
      }
      if (status === 403) {
        expired = true; // подпись истекла (запись долго ждала сети) — спросим свежие URL
        break;
      }
      if (status < 200 || status >= 300) throw new ApiError(status, 's3_error', `part upload ${status}`);
      item.partsDone = (item.partsDone ?? 0) + 1;
      await d.save(item);
      d.onProgress?.(item);
    }
    if (expired) {
      up = await refresh(item, d);
      continue;
    }

    try {
      return sent(
        await call(d.api.POST('/api/v1/uploads/{upload_id}/complete', { params: { path: { upload_id: up.id } } })),
      );
    } catch (e) {
      if (!(e instanceof ApiError)) throw e;
      if (e.code === 'upload_incomplete') up = await refresh(item, d);
      else if (e.code === 'upload_closed' || e.code === 'not_found') up = await restart(item, d);
      else throw e;
    }
  }
  throw new ApiError(0, 'upload_stuck', 'upload did not converge');
}

async function create(item: QueueItem, d: EngineDeps): Promise<Upload> {
  const up = await call(
    d.api.POST('/api/v1/uploads', {
      params: { header: { 'Idempotency-Key': item.idempotencyKey } },
      body: {
        filename: item.filename,
        content_type: item.contentType,
        bytes: item.bytes,
        sha256: item.sha256,
        duration_seconds: item.durationSeconds,
        recorded_at: item.recordedAt,
        source: item.source,
      },
    }),
  );
  item.uploadId = up.id;
  await d.save(item);
  return up;
}

async function refresh(item: QueueItem, d: EngineDeps): Promise<Upload> {
  try {
    return await call(d.api.GET('/api/v1/uploads/{upload_id}', { params: { path: { upload_id: item.uploadId! } } }));
  } catch (e) {
    if (e instanceof ApiError && e.code === 'not_found') return restart(item, d);
    throw e;
  }
}

async function restart(item: QueueItem, d: EngineDeps): Promise<Upload> {
  item.idempotencyKey = d.newKey();
  item.uploadId = undefined;
  item.partsDone = 0;
  return create(item, d);
}

function sent(up: Upload): Sent {
  return { recordingId: up.recording?.id ?? null, duplicate: up.duplicate };
}
