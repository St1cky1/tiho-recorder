// Адрес сервера задаётся при сборке: EXPO_PUBLIC_TIHO_API_URL=https://… npx expo run:ios.
// В сборке для разработки его можно поменять на экране кода (например, на LAN-адрес Mac для телефона).
export const defaultServerUrl = process.env.EXPO_PUBLIC_TIHO_API_URL ?? 'http://localhost:8080';

export const canChangeServer = __DEV__;

/** Проверяет и нормализует адрес сервера: только http(s), без пути, запроса и данных входа. */
export function normalizeServerUrl(input: string): string | null {
  const raw = input.trim();
  const m = /^(https?):\/\/([a-z0-9.-]+|\[[0-9a-f:]+\])(?::(\d{1,5}))?\/?$/i.exec(raw);
  if (!m) return null;
  const [, scheme, host, port] = m;
  if (port && (Number(port) < 1 || Number(port) > 65535)) return null;
  return `${scheme!.toLowerCase()}://${host!.toLowerCase()}${port ? `:${port}` : ''}`;
}
