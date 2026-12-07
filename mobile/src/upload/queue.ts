import { type Api, ApiError, call, sessionEndCodes } from '@/api/client';

import { type PartSender, type Sent, uploadItem } from './engine';
import { permanentErrors, type QueueItem } from './types';

/** Хранилище очереди на телефоне: запись = аудиофайл + метаданные. */
export interface QueueStore {
  list(): Promise<QueueItem[]>;
  save(item: QueueItem): Promise<void>;
  /** Удаляет и файл, и метаданные. */
  remove(item: QueueItem): Promise<void>;
}

export type QueueContext = { api: Api; userId: string };

export type QueueSnapshot = { items: QueueItem[]; sendingId: string | null };

type Deps = {
  store: QueueStore;
  parts: PartSender;
  newKey: () => string;
  now?: () => number;
  /** Таймер следующей попытки; возвращает отмену. */
  schedule?: (ms: number, fn: () => void) => () => void;
  onSent?: (item: QueueItem, sent: Sent) => void;
};

/** Пауза перед повтором: 5 с, 10 с, 20 с … не больше 5 минут. */
export function backoffMs(attempts: number): number {
  return Math.min(5 * 60_000, 5_000 * 2 ** Math.max(0, attempts - 1));
}

/**
 * Очередь отправки. Один проход за раз; новые поводы (запись добавлена, появилась сеть, приложение открыто,
 * фоновая задача) во время прохода запускают ещё один. Записи другого пользователя не трогаются.
 */
export class UploadQueue {
  private ctx: QueueContext | null = null;
  private items: QueueItem[] = [];
  private sendingId: string | null = null;
  private running: Promise<void> | null = null;
  private again = false;
  private ignoreBackoff = false;
  private cancelTimer: (() => void) | null = null;
  private listeners = new Set<(s: QueueSnapshot) => void>();
  private now: () => number;
  private schedule: (ms: number, fn: () => void) => () => void;

  constructor(private deps: Deps) {
    this.now = deps.now ?? Date.now;
    this.schedule =
      deps.schedule ??
      ((ms, fn) => {
        const t = setTimeout(fn, ms);
        return () => clearTimeout(t);
      });
  }

  setContext(ctx: QueueContext | null) {
    this.ctx = ctx;
    this.emit();
    if (ctx) void this.kick();
    else this.cancelTimer?.();
  }

  hasContext() {
    return this.ctx !== null;
  }

  snapshot(): QueueSnapshot {
    const uid = this.ctx?.userId;
    return {
      items: uid ? this.items.filter((i) => i.userId === uid) : [],
      sendingId: this.sendingId,
    };
  }

  subscribe(fn: (s: QueueSnapshot) => void): () => void {
    this.listeners.add(fn);
    return () => this.listeners.delete(fn);
  }

  async add(item: QueueItem) {
    await this.deps.store.save(item);
    this.items = [...this.items.filter((i) => i.id !== item.id), item];
    this.emit();
    await this.kick();
  }

  /** Отправить, что можно. `now` — не ждать пауз между повторами (появилась сеть, открыли приложение). */
  kick(opts: { now?: boolean } = {}): Promise<void> {
    if (opts.now) this.ignoreBackoff = true;
    if (this.running) {
      this.again = true;
      return this.running;
    }
    this.running = this.loop();
    return this.running;
  }

  async retry(id: string) {
    const item = this.items.find((i) => i.id === id);
    if (!item) return;
    Object.assign(item, { status: 'queued', attempts: 0, nextAttemptAt: undefined, error: undefined });
    await this.deps.store.save(item);
    this.emit();
    await this.kick();
  }

  /** Удалить запись с телефона, не отправляя; начатую загрузку отменить на сервере (если получится). */
  async discard(id: string) {
    const item = this.items.find((i) => i.id === id);
    if (!item || id === this.sendingId) return;
    if (item.uploadId && this.ctx) {
      const api = this.ctx.api;
      await call(api.DELETE('/api/v1/uploads/{upload_id}', { params: { path: { upload_id: item.uploadId } } })).catch(
        () => undefined, // не вышло — сервер сам отменит незавершённую загрузку через сутки
      );
    }
    await this.deps.store.remove(item);
    this.items = this.items.filter((i) => i.id !== id);
    this.emit();
  }

  // `running` сбрасывается сразу после проверки `again`, без await между ними: повод, пришедший в конце
  // прохода, либо попадёт в этот цикл, либо запустит новый — но не потеряется.
  private async loop() {
    for (;;) {
      this.again = false;
      try {
        await this.pass();
      } catch {
        // сбой хранилища — попробуем при следующем поводе
      }
      if (!this.again) {
        this.running = null;
        break;
      }
    }
    this.scheduleNext();
  }

  private async pass() {
    this.cancelTimer?.();
    this.cancelTimer = null;
    this.items = await this.deps.store.list();
    this.emit();
    const ignoreBackoff = this.ignoreBackoff;
    this.ignoreBackoff = false;

    const due = (uid: string) =>
      this.items
        .filter((i) => i.userId === uid && i.status === 'queued')
        .filter((i) => ignoreBackoff || !i.nextAttemptAt || Date.parse(i.nextAttemptAt) <= this.now())
        .sort((a, b) => a.createdAt.localeCompare(b.createdAt));

    const ctx = this.ctx;
    if (!ctx) return;
    for (const item of due(ctx.userId)) {
      if (this.ctx !== ctx) return; // вышли из аккаунта посреди прохода
      this.sendingId = item.id;
      this.emit();
      try {
        const sent = await uploadItem(item, {
          api: ctx.api,
          parts: this.deps.parts,
          newKey: this.deps.newKey,
          save: (i) => this.deps.store.save(i),
          onProgress: () => this.emit(),
        });
        await this.deps.store.remove(item);
        this.items = this.items.filter((i) => i.id !== item.id);
        this.deps.onSent?.(item, sent);
      } catch (e) {
        const code = e instanceof ApiError ? e.code : 'client';
        if (sessionEndCodes.has(code)) return; // сеанс закончился — очередь ждёт нового входа
        if (permanentErrors.has(code)) {
          Object.assign(item, { status: 'failed', error: code });
        } else {
          item.attempts += 1;
          item.error = code;
          item.nextAttemptAt = new Date(this.now() + backoffMs(item.attempts)).toISOString();
        }
        await this.deps.store.save(item);
        if (code === 'network') return; // без сети остальные тоже не уйдут
      } finally {
        this.sendingId = null;
        this.emit();
      }
    }
  }

  private scheduleNext() {
    const uid = this.ctx?.userId;
    if (!uid) return;
    const waits = this.items
      .filter((i) => i.userId === uid && i.status === 'queued' && i.nextAttemptAt)
      .map((i) => Date.parse(i.nextAttemptAt!) - this.now());
    if (!waits.length) return;
    this.cancelTimer?.();
    this.cancelTimer = this.schedule(Math.max(1_000, Math.min(...waits)), () => void this.kick());
  }

  private emit() {
    const s = this.snapshot();
    for (const fn of this.listeners) fn(s);
  }
}
