// SecureStore в тестах — словарь в памяти.
jest.mock('expo-secure-store', () => {
  const store = new Map<string, string>();
  return {
    AFTER_FIRST_UNLOCK_THIS_DEVICE_ONLY: 'AFTER_FIRST_UNLOCK_THIS_DEVICE_ONLY',
    getItemAsync: jest.fn(async (k: string) => store.get(k) ?? null),
    setItemAsync: jest.fn(async (k: string, v: string) => void store.set(k, v)),
    deleteItemAsync: jest.fn(async (k: string) => void store.delete(k)),
    __store: store,
  };
});

jest.mock('expo-haptics', () => ({ selectionAsync: jest.fn(async () => undefined) }));

jest.mock('expo-network', () => ({
  addNetworkStateListener: jest.fn(() => ({ remove: jest.fn() })),
  getNetworkStateAsync: jest.fn(async () => ({ isConnected: true, isInternetReachable: true })),
}));

// Фоновых задач в тестах нет: очередь будят вход, сеть и возврат в приложение.
jest.mock('expo-task-manager', () => ({
  defineTask: jest.fn(),
  isTaskRegisteredAsync: jest.fn(async () => false),
}));
jest.mock('expo-background-task', () => ({
  BackgroundTaskResult: { Success: 1, Failed: 2 },
  BackgroundTaskStatus: { Restricted: 1, Available: 2 },
  getStatusAsync: jest.fn(async () => 1),
  registerTaskAsync: jest.fn(async () => undefined),
}));

jest.mock('expo-crypto', () => ({ randomUUID: () => require('node:crypto').randomUUID() }));

// Файлы очереди в тестах — в памяти (см. test/memoryFiles.ts).
jest.mock('@/upload/native', () => require('./test/memoryFiles'));

// Плеер в тестах: проверяем, что экран просит перемотать и играть; статус меняет сам тест.
jest.mock('expo-audio', () => {
  const player = { play: jest.fn(), pause: jest.fn(), seekTo: jest.fn(async () => undefined) };
  const status = { playing: false, currentTime: 0, duration: 0, didJustFinish: false };
  return {
    useAudioPlayer: jest.fn(() => player),
    useAudioPlayerStatus: jest.fn(() => status),
    setAudioModeAsync: jest.fn(async () => undefined),
    __player: player,
    __status: status,
  };
});

// Локальные уведомления в тестах: расписание — словарь в памяти; `__respond` имитирует тап по уведомлению.
jest.mock('expo-notifications', () => {
  const scheduled = new Map<string, { identifier: string; content: unknown; trigger: unknown }>();
  const listeners = new Set<(mockRes: unknown) => void>();
  return {
    AndroidImportance: { HIGH: 4 },
    SchedulableTriggerInputTypes: { DATE: 'date' },
    setNotificationHandler: jest.fn(),
    getPermissionsAsync: jest.fn(async () => ({ granted: true, canAskAgain: true, status: 'granted' })),
    requestPermissionsAsync: jest.fn(async () => ({ granted: true, canAskAgain: true, status: 'granted' })),
    setNotificationChannelAsync: jest.fn(async () => null),
    getAllScheduledNotificationsAsync: jest.fn(async () => [...scheduled.values()]),
    scheduleNotificationAsync: jest.fn(async (mockReq: { identifier: string; content: unknown; trigger: unknown }) => {
      scheduled.set(mockReq.identifier, mockReq);
      return mockReq.identifier;
    }),
    cancelScheduledNotificationAsync: jest.fn(async (mockId: string) => void scheduled.delete(mockId)),
    getLastNotificationResponse: jest.fn(() => null),
    addNotificationResponseReceivedListener: jest.fn((fn: (mockRes: unknown) => void) => {
      listeners.add(fn);
      return { remove: () => listeners.delete(fn) };
    }),
    __scheduled: scheduled,
    __respond: (mockRes: unknown) => listeners.forEach((fn) => fn(mockRes)),
  };
});
