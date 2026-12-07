import { randomUUID } from 'expo-crypto';
import { useSyncExternalStore } from 'react';

import { adoptFile, FileQueueStore, nativeParts } from './native';
import { UploadQueue, type QueueSnapshot } from './queue';
import type { QueueItem } from './types';

// Одна очередь на приложение (и на фоновую задачу в том же процессе).
const sentListeners = new Set<() => void>();

export const uploadQueue = new UploadQueue({
  store: new FileQueueStore(),
  parts: nativeParts,
  newKey: randomUUID,
  onSent: () => sentListeners.forEach((fn) => fn()),
});

/** Сервер принял запись: экраны обновляют список. */
export function onRecordingSent(fn: () => void): () => void {
  sentListeners.add(fn);
  return () => sentListeners.delete(fn);
}

let snapshot: QueueSnapshot = uploadQueue.snapshot();
uploadQueue.subscribe((s) => {
  snapshot = { items: s.items.map((i) => ({ ...i })), sendingId: s.sendingId };
});

export function useUploadQueue(): QueueSnapshot {
  return useSyncExternalStore(
    (fn) => uploadQueue.subscribe(fn),
    () => snapshot,
  );
}

const extByType: Record<string, string> = {
  'audio/mp4': '.m4a',
  'audio/x-m4a': '.m4a',
  'audio/m4a': '.m4a',
  'audio/aac': '.aac',
  'audio/mpeg': '.mp3',
  'audio/mp3': '.mp3',
  'audio/ogg': '.ogg',
  'audio/opus': '.opus',
  'audio/wav': '.wav',
  'audio/x-wav': '.wav',
  'audio/webm': '.webm',
  'audio/flac': '.flac',
  'audio/3gpp': '.3gp',
  'audio/amr': '.amr',
  'audio/x-caf': '.caf',
  'audio/aiff': '.aiff',
};

const typeByExt: Record<string, string> = {
  m4a: 'audio/mp4',
  mp4: 'audio/mp4',
  aac: 'audio/aac',
  mp3: 'audio/mpeg',
  ogg: 'audio/ogg',
  oga: 'audio/ogg',
  opus: 'audio/ogg',
  wav: 'audio/wav',
  webm: 'audio/webm',
  flac: 'audio/flac',
  '3gp': 'audio/3gpp',
  amr: 'audio/amr',
  caf: 'audio/x-caf',
  aif: 'audio/aiff',
  aiff: 'audio/aiff',
};

/** Тип файла: из «Файлов» он бывает пустым или `application/octet-stream` — тогда по расширению. */
export function audioType(name: string, mimeType?: string | null): string | null {
  if (mimeType?.startsWith('audio/')) return mimeType;
  const ext = /\.([a-z0-9]+)$/i.exec(name)?.[1]?.toLowerCase();
  return (ext && typeByExt[ext]) || null;
}

export function extensionFor(name: string, contentType: string): string {
  const ext = /\.([a-z0-9]{1,5})$/i.exec(name)?.[1];
  return ext ? `.${ext.toLowerCase()}` : (extByType[contentType] ?? '.audio');
}

type Enqueue = {
  sourceUri: string;
  userId: string;
  filename: string;
  contentType: string;
  source: QueueItem['source'];
  recordedAt: Date;
  durationSeconds?: number;
};

/** Переносит файл в очередь, считает размер и SHA-256 (поиск дублей) и ставит на отправку. */
export async function enqueue(e: Enqueue): Promise<QueueItem> {
  const id = randomUUID();
  const file = await adoptFile(id, e.sourceUri, extensionFor(e.filename, e.contentType));
  let sha256: string | undefined;
  try {
    sha256 = (await file.digest('SHA-256')).toLowerCase();
  } catch {
    // без хэша сервер просто не найдёт дубль
  }
  const item: QueueItem = {
    id,
    userId: e.userId,
    idempotencyKey: randomUUID(),
    file: file.name,
    filename: e.filename.slice(0, 255),
    contentType: e.contentType,
    bytes: file.size,
    sha256,
    durationSeconds: e.durationSeconds,
    recordedAt: e.recordedAt.toISOString(),
    source: e.source,
    createdAt: new Date().toISOString(),
    status: 'queued',
    attempts: 0,
  };
  await uploadQueue.add(item);
  return item;
}
