import type { PartSender } from '@/upload/engine';
import { backoffMs, UploadQueue } from '@/upload/queue';

import { FakeUploads, item, MemoryStore, newKey, PART } from '../test/fakeUploads';

const NOW = Date.parse('2026-12-07T10:00:00Z');

function setup(parts?: PartSender) {
  const server = new FakeUploads();
  const store = new MemoryStore();
  const sent: { id: string; recordingId: string | null; duplicate: boolean }[] = [];
  const timers: number[] = [];
  const sender = parts ?? server.sender();
  const queue = new UploadQueue({
    store,
    parts: sender,
    newKey,
    now: () => NOW,
    schedule: (ms) => {
      timers.push(ms);
      return () => undefined;
    },
    onSent: (i, s) => sent.push({ id: i.id, ...s }),
  });
  const api = server.api();
  return { server, store, queue, sent, timers, api, sender };
}

/** Отправитель частей, который падает (обрыв сети) на n-й по счёту части. */
function failingAt(server: FakeUploads, n: number): PartSender & { puts: string[] } {
  const inner = server.sender();
  let calls = 0;
  return {
    puts: inner.puts,
    exists: inner.exists,
    putPart: async (...args) => {
      if (++calls === n) throw new TypeError('Network request failed');
      return inner.putPart(...args);
    },
  };
}

test('sends parts by part_size, completes and removes the local file', async () => {
  const { server, store, queue, sent, api, sender } = setup();
  queue.setContext({ api, userId: 'user-1' });
  await queue.add(item());

  expect((sender as ReturnType<FakeUploads['sender']>).puts).toEqual([`1:${PART}`, `2:${PART}`, `3:${2 << 20}`]);
  expect(server.log).toEqual(['POST /api/v1/uploads', 'POST /api/v1/uploads/:id/complete']);
  expect(sent).toEqual([{ id: 'rec-1', recordingId: expect.any(String), duplicate: false }]);
  expect(store.items.size).toBe(0);
  expect(store.removed).toEqual(['rec-1']);
  expect(queue.snapshot().items).toEqual([]);
});

test('network drop mid-upload: resumes the same upload, sends only missing parts', async () => {
  const server = new FakeUploads();
  const store = new MemoryStore();
  const flaky = failingAt(server, 2);
  const timers: number[] = [];
  let parts: PartSender = flaky;
  const queue = new UploadQueue({
    store,
    parts: { exists: () => true, putPart: (...a) => parts.putPart(...a) },
    newKey,
    now: () => NOW,
    schedule: (ms) => (timers.push(ms), () => undefined),
  });
  queue.setContext({ api: server.api(), userId: 'user-1' });
  await queue.add(item());

  const saved = store.items.get('rec-1')!;
  expect(saved).toMatchObject({ status: 'queued', attempts: 1, error: 'network', partsDone: 1, partsTotal: 3 });
  expect(saved.uploadId).toBeDefined();
  expect(saved.nextAttemptAt).toBe(new Date(NOW + 5_000).toISOString());
  expect(timers).toEqual([5_000]);

  // Сеть вернулась.
  const good = server.sender();
  parts = good;
  await queue.kick({ now: true });
  expect(good.puts).toEqual([`2:${PART}`, `3:${2 << 20}`]);
  expect(server.log.filter((l) => l === 'POST /api/v1/uploads')).toHaveLength(1);
  expect(server.log).toContain('GET /api/v1/uploads/:id');
  expect(store.items.size).toBe(0);
});

test('backoff is respected unless the queue is kicked "now"', async () => {
  const { server, store, queue, api } = setup();
  queue.setContext({ api, userId: 'user-1' });
  server.networkDownFor = 1;
  await queue.add(item());
  expect(store.items.get('rec-1')!.attempts).toBe(1);

  server.log.length = 0;
  await queue.kick();
  expect(server.log).toEqual([]); // пауза ещё не прошла
  await queue.kick({ now: true });
  expect(store.items.size).toBe(0);
});

test('expired part URL (403) → fresh URLs → continue', async () => {
  const server = new FakeUploads();
  const { store, queue, api } = setup(server.sender({ expiredOnce: true }));
  // setup создал свой сервер; используем один и тот же
  void api;
  queue.setContext({ api: server.api(), userId: 'user-1' });
  await queue.add(item());
  expect(store.items.size).toBe(0);
  expect(server.log).toEqual(['POST /api/v1/uploads', 'GET /api/v1/uploads/:id', 'POST /api/v1/uploads/:id/complete']);
});

test('upload forgotten by the server (404) or aborted after a day → new key, new upload', async () => {
  for (const kind of ['forgotten', 'aborted'] as const) {
    const { server, store, queue, api } = setup();
    const it = item({ uploadId: '00000000-0000-4000-8000-0000000000ff', idempotencyKey: 'old-key' });
    if (kind === 'aborted') {
      server.uploads.set(it.uploadId!, {
        id: it.uploadId!,
        key: 'old-key',
        bytes: it.bytes,
        status: 'aborted',
        received: new Map(),
      });
      server.byKey.set('old-key', it.uploadId!);
    }
    await store.save(it);
    queue.setContext({ api, userId: 'user-1' });
    await queue.kick();
    expect(store.items.size).toBe(0);
    const keys = [...server.byKey.keys()];
    expect(keys.filter((k) => k !== 'old-key')).toHaveLength(1);
  }
});

test('complete says upload_incomplete (S3 lost a part) → refresh and re-send it', async () => {
  const server = new FakeUploads();
  const inner = server.sender();
  let dropped = false;
  const lossy: PartSender = {
    exists: () => true,
    putPart: async (it, offset, length, url) => {
      if (!dropped && url.endsWith('/2')) {
        dropped = true;
        return 200; // S3 ответил, но часть не сохранилась
      }
      return inner.putPart(it, offset, length, url);
    },
  };
  const { store, queue } = setup(lossy);
  queue.setContext({ api: server.api(), userId: 'user-1' });
  await queue.add(item());
  expect(store.items.size).toBe(0);
  expect(inner.puts).toEqual([`1:${PART}`, `3:${2 << 20}`, `2:${PART}`]);
});

test('duplicate file by sha256: nothing uploaded, existing recording', async () => {
  const { server, store, queue, sent, api, sender } = setup();
  server.existing.set('a'.repeat(64), '00000000-0000-4000-8000-00000000abcd');
  queue.setContext({ api, userId: 'user-1' });
  await queue.add(item({ sha256: 'a'.repeat(64) }));
  expect((sender as ReturnType<FakeUploads['sender']>).puts).toEqual([]);
  expect(sent[0]).toMatchObject({ recordingId: '00000000-0000-4000-8000-00000000abcd', duplicate: true });
  expect(store.items.size).toBe(0);
});

test('permanent error (413) waits for the user; retry() sends again', async () => {
  const { server, store, queue, api } = setup();
  queue.setContext({ api, userId: 'user-1' });
  server.nextStatus = 413;
  await queue.add(item());
  expect(store.items.get('rec-1')).toMatchObject({ status: 'failed', error: 'file_too_large', attempts: 0 });

  server.log.length = 0;
  await queue.kick({ now: true });
  expect(server.log).toEqual([]);

  await queue.retry('rec-1');
  expect(store.items.size).toBe(0);
});

test('missing audio file is a permanent failure', async () => {
  const server = new FakeUploads();
  const { store, queue } = setup(server.sender({ missing: true }));
  queue.setContext({ api: server.api(), userId: 'user-1' });
  await queue.add(item());
  expect(store.items.get('rec-1')).toMatchObject({ status: 'failed', error: 'file_missing' });
  expect(server.log).toEqual([]);
});

test('401 stops the pass without spending an attempt', async () => {
  const { server, store, queue, api } = setup();
  queue.setContext({ api, userId: 'user-1' });
  server.nextStatus = 401;
  await store.save(item({ id: 'a', createdAt: '2026-12-07T09:00:01Z' }));
  await store.save(item({ id: 'b', createdAt: '2026-12-07T09:00:02Z' }));
  await queue.kick();
  expect(server.log).toEqual(['POST /api/v1/uploads']);
  expect(store.items.get('a')).toMatchObject({ status: 'queued', attempts: 0 });
});

test('network error stops the pass; other recordings wait for the next one', async () => {
  const { server, store, queue, api } = setup();
  queue.setContext({ api, userId: 'user-1' });
  server.networkDownFor = 1;
  await store.save(item({ id: 'a', createdAt: '2026-12-07T09:00:01Z' }));
  await store.save(item({ id: 'b', createdAt: '2026-12-07T09:00:02Z' }));
  await queue.kick();
  expect(server.log).toEqual(['POST /api/v1/uploads']);
  expect(store.items.get('b')).toMatchObject({ attempts: 0 });
});

test("another user's recordings stay on the phone until that user signs in", async () => {
  const { server, store, queue, api } = setup();
  await store.save(item({ id: 'mine', userId: 'user-1' }));
  await store.save(item({ id: 'theirs', userId: 'user-2' }));
  queue.setContext({ api, userId: 'user-1' });
  await queue.kick();
  expect([...store.items.keys()]).toEqual(['theirs']);
  expect(queue.snapshot().items).toEqual([]);

  queue.setContext(null);
  server.log.length = 0;
  await queue.kick();
  expect(server.log).toEqual([]);

  queue.setContext({ api, userId: 'user-2' });
  await queue.kick();
  expect(store.items.size).toBe(0);
});

test('discard aborts the server upload and deletes the file', async () => {
  const { server, store, queue, api } = setup();
  queue.setContext({ api, userId: 'user-1' });
  server.nextStatus = 413;
  await queue.add(item({ uploadId: undefined }));
  // загрузка не создана (413 на POST) — отмена только локальная
  await queue.discard('rec-1');
  expect(store.removed).toEqual(['rec-1']);
  expect(server.log.some((l) => l.startsWith('DELETE'))).toBe(false);

  const withUpload = item({ id: 'rec-2' });
  server.networkDownFor = 0;
  const failing = setup(failingAt(server, 1));
  failing.queue.setContext({ api, userId: 'user-1' });
  await failing.queue.add(withUpload);
  expect(failing.store.items.get('rec-2')!.uploadId).toBeDefined();
  await failing.queue.discard('rec-2');
  expect(server.log).toContain('DELETE /api/v1/uploads/:id');
  expect(failing.store.items.size).toBe(0);
});

test('backoff grows to 5 minutes', () => {
  expect([1, 2, 3, 4, 7, 20].map(backoffMs)).toEqual([5_000, 10_000, 20_000, 40_000, 300_000, 300_000]);
});
