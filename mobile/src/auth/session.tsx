import { getCalendars } from 'expo-localization';
import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from 'react';

import { type Api, ApiError, call, createApi, type Me, type SessionCreated } from '@/api/client';
import { defaultServerUrl } from '@/config';
import { t } from '@/i18n/ru';

import { type PendingRegistration, storage } from './storage';
import { sessionToken } from './token';

export type SessionState =
  | { status: 'loading' }
  | { status: 'signedOut'; onboarded: boolean; registration: PendingRegistration | null; notice: string | null }
  | { status: 'signedIn'; me: Me | null };

type SessionContext = {
  state: SessionState;
  api: Api;
  serverUrl: string;
  setServerUrl: (url: string | null) => Promise<void>;
  signIn: (session: SessionCreated) => Promise<void>;
  signOut: () => Promise<void>;
  setRegistration: (r: PendingRegistration | null) => Promise<void>;
  setMe: (me: Me) => void;
};

const Ctx = createContext<SessionContext | null>(null);

export function useSession(): SessionContext {
  const ctx = useContext(Ctx);
  if (!ctx) throw new Error('useSession outside SessionProvider');
  return ctx;
}

export function deviceTimezone(): string | null {
  return getCalendars()[0]?.timeZone ?? null;
}

/** Срок задачи («в пятницу») сервер считает в поясе пользователя — держим его равным поясу телефона. */
export async function syncTimezone(api: Api, me: Me, tz: string | null): Promise<Me> {
  if (!tz || tz === me.timezone) return me;
  return call(api.PATCH('/api/v1/me', { body: { timezone: tz } }));
}

export function SessionProvider({ children }: { children: ReactNode }) {
  const [state, setState] = useState<SessionState>({ status: 'loading' });
  const [serverUrl, setServer] = useState(defaultServerUrl);

  const endSession = useCallback(async (notice: string | null) => {
    sessionToken.set(null);
    await storage.clearSession();
    setState({ status: 'signedOut', onboarded: true, registration: null, notice });
  }, []);

  const api = useMemo(
    () =>
      createApi({
        baseUrl: serverUrl,
        getToken: sessionToken.get,
        onSessionEnded: () => {
          if (sessionToken.get()) void endSession(t.errors.sessionEnded);
        },
      }),
    [serverUrl, endSession],
  );

  // Восстановление при запуске: токен и профиль из SecureStore, без сети — приложение работает и офлайн.
  useEffect(() => {
    let alive = true;
    (async () => {
      const [server, saved, me, registration, onboarded] = await Promise.all([
        storage.getServer(),
        storage.getToken(),
        storage.getMe(),
        storage.getRegistration(),
        storage.isOnboarded(),
      ]);
      if (!alive) return;
      if (server) setServer(server);
      sessionToken.set(saved);
      setState(saved ? { status: 'signedIn', me } : { status: 'signedOut', onboarded, registration, notice: null });
    })().catch(() => alive && setState({ status: 'signedOut', onboarded: false, registration: null, notice: null }));
    return () => {
      alive = false;
    };
  }, []);

  // После входа и при запуске: свежий профиль и часовой пояс телефона. Ошибка сети не мешает работать.
  const signedIn = state.status === 'signedIn';
  useEffect(() => {
    if (!signedIn) return;
    let alive = true;
    (async () => {
      let me = await call(api.GET('/api/v1/me'));
      me = await syncTimezone(api, me, deviceTimezone());
      if (!alive || !sessionToken.get()) return;
      await storage.saveMe(me);
      setState({ status: 'signedIn', me });
    })().catch((e: unknown) => {
      if (!(e instanceof ApiError)) console.warn('profile refresh failed');
    });
    return () => {
      alive = false;
    };
  }, [signedIn, api]);

  const value = useMemo<SessionContext>(
    () => ({
      state,
      api,
      serverUrl,
      async setServerUrl(url) {
        await storage.setServer(url);
        setServer(url ?? defaultServerUrl);
      },
      async signIn(session) {
        if (!session.token) throw new ApiError(0, 'internal', 'no token in session');
        await storage.saveSession(session.token, session.user);
        await storage.clearRegistration();
        await storage.setOnboarded();
        sessionToken.set(session.token);
        setState({ status: 'signedIn', me: session.user });
      },
      async signOut() {
        // Сначала отзываем сеанс на сервере; без сети токен всё равно стирается с телефона.
        await call(api.DELETE('/api/v1/auth/session')).catch(() => undefined);
        await endSession(null);
      },
      async setRegistration(r) {
        if (r) await storage.saveRegistration(r);
        else await storage.clearRegistration();
        setState((s) => (s.status === 'signedOut' ? { ...s, registration: r } : s));
      },
      setMe(me) {
        void storage.saveMe(me);
        setState((s) => (s.status === 'signedIn' ? { status: 'signedIn', me } : s));
      },
    }),
    [state, api, serverUrl, endSession],
  );

  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}
