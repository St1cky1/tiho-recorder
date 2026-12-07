import * as BackgroundTask from 'expo-background-task';
import * as TaskManager from 'expo-task-manager';

import { createApi } from '@/api/client';
import { storage } from '@/auth/storage';
import { sessionToken } from '@/auth/token';
import { defaultServerUrl } from '@/config';

import { uploadQueue } from './runtime';

// Фоновая отправка: система будит приложение (iOS — BGTaskScheduler, Android — WorkManager) не чаще
// раза в 15 минут и только с сетью. Если приложение открыто, очередь уже знает сеанс; иначе — берём его
// из SecureStore (доступен после первой разблокировки).
export const UPLOAD_TASK = 'tiho-upload-queue';

TaskManager.defineTask(UPLOAD_TASK, async () => {
  try {
    if (!uploadQueue.hasContext()) {
      const [token, me, server] = await Promise.all([storage.getToken(), storage.getMe(), storage.getServer()]);
      if (!token || !me) return BackgroundTask.BackgroundTaskResult.Success;
      sessionToken.set(token);
      const api = createApi({
        baseUrl: server ?? defaultServerUrl,
        getToken: sessionToken.get,
        onSessionEnded: () => uploadQueue.setContext(null), // выход оформит приложение при открытии
      });
      uploadQueue.setContext({ api, userId: me.id });
    }
    await uploadQueue.kick({ now: true });
    return BackgroundTask.BackgroundTaskResult.Success;
  } catch {
    return BackgroundTask.BackgroundTaskResult.Failed;
  }
});

export async function registerUploadTask(): Promise<void> {
  try {
    const status = await BackgroundTask.getStatusAsync();
    if (status !== BackgroundTask.BackgroundTaskStatus.Available) return;
    if (await TaskManager.isTaskRegisteredAsync(UPLOAD_TASK)) return;
    await BackgroundTask.registerTaskAsync(UPLOAD_TASK, { minimumInterval: 15 });
  } catch {
    // фоновые задачи недоступны (симулятор iOS, ограничения системы) — отправка при открытии приложения
  }
}
