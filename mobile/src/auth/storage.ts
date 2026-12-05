import * as SecureStore from 'expo-secure-store';

import type { Me } from '@/api/client';

// Всё в SecureStore (Keychain / Keystore). Токен доступен после первой разблокировки: фоновая отправка записей
// (шаг 6b) работает при заблокированном экране. Только на этом устройстве — в резервные копии не попадает.
const options: SecureStore.SecureStoreOptions = {
  keychainAccessible: SecureStore.AFTER_FIRST_UNLOCK_THIS_DEVICE_ONLY,
};

const keys = {
  token: 'tiho.session.token',
  me: 'tiho.session.me',
  registration: 'tiho.registration',
  server: 'tiho.server',
  onboarded: 'tiho.onboarded',
} as const;

export type PendingRegistration = { id: string; pollSecret: string };

async function getJSON<T>(key: string): Promise<T | null> {
  const raw = await SecureStore.getItemAsync(key, options);
  if (!raw) return null;
  try {
    return JSON.parse(raw) as T;
  } catch {
    await SecureStore.deleteItemAsync(key, options);
    return null;
  }
}

const setJSON = (key: string, value: unknown) => SecureStore.setItemAsync(key, JSON.stringify(value), options);

export const storage = {
  getToken: () => SecureStore.getItemAsync(keys.token, options),
  getMe: () => getJSON<Me>(keys.me),
  async saveSession(token: string, me: Me) {
    await SecureStore.setItemAsync(keys.token, token, options);
    await setJSON(keys.me, me);
  },
  saveMe: (me: Me) => setJSON(keys.me, me),
  async clearSession() {
    await SecureStore.deleteItemAsync(keys.token, options);
    await SecureStore.deleteItemAsync(keys.me, options);
  },

  getRegistration: () => getJSON<PendingRegistration>(keys.registration),
  saveRegistration: (r: PendingRegistration) => setJSON(keys.registration, r),
  clearRegistration: () => SecureStore.deleteItemAsync(keys.registration, options),

  getServer: () => SecureStore.getItemAsync(keys.server, options),
  async setServer(url: string | null) {
    if (url) await SecureStore.setItemAsync(keys.server, url, options);
    else await SecureStore.deleteItemAsync(keys.server, options);
  },

  async isOnboarded() {
    return (await SecureStore.getItemAsync(keys.onboarded, options)) === '1';
  },
  setOnboarded: () => SecureStore.setItemAsync(keys.onboarded, '1', options),
};
