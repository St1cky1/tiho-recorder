import { Stack } from 'expo-router';
import * as SplashScreen from 'expo-splash-screen';
import { StatusBar } from 'expo-status-bar';
import { useEffect } from 'react';
import { SafeAreaProvider } from 'react-native-safe-area-context';

import { SessionProvider, useSession } from '@/auth/session';
import { useReminders } from '@/reminders/useReminders';
import { colors } from '@/theme';
import '@/upload/background'; // фоновая задача объявляется при загрузке бандла
import { useUploadDriver } from '@/upload/useUploadDriver';

void SplashScreen.preventAutoHideAsync().catch(() => undefined);

export default function RootLayout() {
  return (
    <SafeAreaProvider style={{ backgroundColor: colors.bg }}>
      <SessionProvider>
        <StatusBar style="light" />
        <RootNavigator />
      </SessionProvider>
    </SafeAreaProvider>
  );
}

// Без входа доступны только онбординг, код и заявка; после входа — вкладки. Смена сеанса сама уводит
// на `index`, а он — на нужный экран.
function RootNavigator() {
  const { state } = useSession();
  const loading = state.status === 'loading';
  const signedIn = state.status === 'signedIn';
  useUploadDriver();
  useReminders();

  useEffect(() => {
    if (!loading) void SplashScreen.hideAsync().catch(() => undefined);
  }, [loading]);

  if (loading) return null;

  return (
    <Stack screenOptions={{ headerShown: false, contentStyle: { backgroundColor: colors.bg }, animation: 'fade' }}>
      <Stack.Screen name="index" />
      <Stack.Protected guard={signedIn}>
        <Stack.Screen name="(tabs)" />
        <Stack.Screen name="record" options={{ presentation: 'fullScreenModal', animation: 'slide_from_bottom' }} />
        <Stack.Screen name="recording/[id]" options={{ animation: 'slide_from_right' }} />
        <Stack.Screen name="archive" options={{ animation: 'slide_from_right' }} />
      </Stack.Protected>
      <Stack.Protected guard={!signedIn}>
        <Stack.Screen name="onboarding" />
        <Stack.Screen name="code" options={{ animation: 'slide_from_right' }} />
        <Stack.Screen name="request" options={{ animation: 'slide_from_right' }} />
        <Stack.Screen name="waiting" />
      </Stack.Protected>
    </Stack>
  );
}
