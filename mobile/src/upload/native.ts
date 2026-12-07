import { Directory, File, Paths, UploadType } from 'expo-file-system';

import type { PartSender } from './engine';
import type { QueueStore } from './queue';
import type { QueueItem } from './types';

// Очередь на диске: Documents/uploads/<id>/{item.json, audio.<ext>}. Documents система не чистит,
// в отличие от кэша, — запись с улицы доживёт до сети.
const root = () => new Directory(Paths.document, 'uploads');
const itemDir = (id: string) => new Directory(root(), id);

export const audioFile = (item: Pick<QueueItem, 'id' | 'file'>) => new File(itemDir(item.id), item.file);

export class FileQueueStore implements QueueStore {
  async list(): Promise<QueueItem[]> {
    const dir = root();
    if (!dir.exists) return [];
    const items: QueueItem[] = [];
    for (const entry of dir.list()) {
      if (!(entry instanceof Directory)) continue;
      const meta = new File(entry, 'item.json');
      if (!meta.exists) continue;
      try {
        items.push(JSON.parse(await meta.text()) as QueueItem);
      } catch {
        // повреждённые метаданные: файл записи не трогаем, пропускаем
      }
    }
    return items;
  }

  async save(item: QueueItem): Promise<void> {
    const dir = itemDir(item.id);
    dir.create({ intermediates: true, idempotent: true });
    // Пишем во временный файл и переименовываем: обрыв посреди записи не испортит метаданные.
    const tmp = new File(dir, 'item.json.tmp');
    tmp.create({ overwrite: true });
    await tmp.write(JSON.stringify(item));
    await tmp.move(new File(dir, 'item.json'), { overwrite: true });
  }

  async remove(item: QueueItem): Promise<void> {
    const dir = itemDir(item.id);
    if (dir.exists) dir.delete();
  }
}

/** Новая папка записи: переносит файл (запись с микрофона или копию из «Файлов») в очередь. */
export async function adoptFile(id: string, sourceUri: string, ext: string): Promise<File> {
  const dir = itemDir(id);
  dir.create({ intermediates: true, idempotent: true });
  const dest = new File(dir, `audio${ext}`);
  await new File(sourceUri).move(dest);
  return dest;
}

/**
 * Часть файла: читаем диапазон, кладём во временный файл и отправляем нативно (`PUT` по подписанному URL).
 * На iOS отправка идёт в фоновой сессии URLSession и не обрывается, когда приложение свернули.
 */
export const nativeParts: PartSender = {
  exists: (item) => audioFile(item).exists,
  async putPart(item, offset, length, url) {
    const handle = audioFile(item).open();
    let bytes: Uint8Array;
    try {
      handle.offset = offset;
      bytes = await handle.readBytes(length);
    } finally {
      handle.close();
    }
    if (bytes.length !== length) throw new Error('short read');
    const part = new File(Paths.cache, `upload-${item.id}-${offset}.part`);
    part.create({ overwrite: true });
    await part.write(bytes);
    try {
      const res = await part.upload(url, { httpMethod: 'PUT', uploadType: UploadType.BINARY_CONTENT });
      return res.status;
    } finally {
      if (part.exists) part.delete();
    }
  },
};
