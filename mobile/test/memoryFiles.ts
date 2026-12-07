// Замена src/upload/native.ts в Jest: очередь в памяти, «файлы» — записи в словаре.
import type { PartSender } from '@/upload/engine';
import type { QueueItem } from '@/upload/types';

import { MemoryStore } from './fakeUploads';

export const files = new Map<string, number>(); // путь → размер
export const store = new MemoryStore();

export class FileQueueStore {
  list = () => store.list();
  save = (i: QueueItem) => store.save(i);
  remove = async (i: QueueItem) => {
    files.delete(`${i.id}/${i.file}`);
    await store.remove(i);
  };
}

export async function adoptFile(id: string, sourceUri: string, ext: string) {
  const size = files.get(sourceUri) ?? 0;
  files.delete(sourceUri);
  const name = `audio${ext}`;
  files.set(`${id}/${name}`, size);
  return { name, size, digest: async () => 'ab'.repeat(32) };
}

/** Куда «уходят» части: тест подставляет отправителя из FakeUploads. */
export const partSender: { current: PartSender | null } = { current: null };

export const nativeParts: PartSender = {
  exists: (i) => files.has(`${i.id}/${i.file}`),
  putPart: (i, offset, length, url) => {
    if (!partSender.current) throw new Error('no part sender');
    return partSender.current.putPart(i, offset, length, url);
  },
};

export function reset() {
  files.clear();
  store.items.clear();
  store.removed.length = 0;
  partSender.current = null;
}
