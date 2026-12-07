// Запись, ждущая отправки на сервер. Хранится на телефоне (папка очереди), пока сервер её не принял.
export type QueueItem = {
  /** Локальный id (папка в очереди). */
  id: string;
  /** Чья запись: очередь отправляет только записи вошедшего пользователя. */
  userId: string;
  /** Idempotency-Key для POST /uploads; меняется, только если прежняя загрузка истекла или отменена. */
  idempotencyKey: string;
  /** Имя аудиофайла внутри папки записи. */
  file: string;
  filename: string;
  contentType: string;
  bytes: number;
  sha256?: string;
  durationSeconds?: number;
  recordedAt: string;
  source: 'app_recording' | 'import';
  createdAt: string;

  status: 'queued' | 'failed';
  uploadId?: string;
  partSize?: number;
  /** Сколько частей S3 уже принял — для прогресса. */
  partsDone?: number;
  partsTotal?: number;
  attempts: number;
  /** Не раньше этого момента (ISO) — пауза между повторами. */
  nextAttemptAt?: string;
  /** Код последней ошибки (из контракта или свой) — без текста записи. */
  error?: string;
};

/** Ошибки, которые не исправятся повтором: запись ждёт решения пользователя. */
export const permanentErrors = new Set([
  'validation_error',
  'file_too_large',
  'audio_too_long',
  'unsupported_media',
  'file_missing',
]);
