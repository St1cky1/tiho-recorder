import { router, useFocusEffect } from 'expo-router';
import { useCallback, useState } from 'react';
import { AppState, StyleSheet, View } from 'react-native';

import { POLL_INTERVAL_MS, pollRegistration } from '@/auth/registration';
import { useSession } from '@/auth/session';
import { t } from '@/i18n/ru';
import { type } from '@/theme';
import { Orb } from '@/ui/Orb';
import { Button, Screen, Title, Txt } from '@/ui/kit';

// Опрос заявки каждые 5 с, пока экран открыт и приложение на переднем плане.
export default function Waiting() {
  const { api, state, signIn, setRegistration } = useSession();
  const registration = state.status === 'signedOut' ? state.registration : null;
  const [ended, setEnded] = useState<string | null>(null);

  useFocusEffect(
    useCallback(() => {
      if (!registration) return;
      let alive = true;
      let timer: ReturnType<typeof setTimeout> | undefined;

      const tick = async () => {
        if (!alive) return;
        try {
          const res = await pollRegistration(api, registration);
          if (!alive) return;
          if (res.kind === 'approved') return void (await signIn(res.session));
          if (res.kind !== 'pending') {
            setEnded(
              res.kind === 'rejected' ? t.waiting.rejected : res.kind === 'lost' ? t.waiting.lost : t.waiting.gone,
            );
            await setRegistration(null);
            return;
          }
        } catch {
          // Нет сети или сервер недоступен — просто спросим ещё раз.
        }
        if (alive && AppState.currentState === 'active') timer = setTimeout(tick, POLL_INTERVAL_MS);
      };

      void tick();
      const sub = AppState.addEventListener('change', (s) => {
        if (s === 'active' && alive) {
          clearTimeout(timer);
          void tick();
        }
      });
      return () => {
        alive = false;
        clearTimeout(timer);
        sub.remove();
      };
    }, [api, registration, signIn, setRegistration]),
  );

  return (
    <Screen edges={['top', 'bottom']} style={styles.screen}>
      <View style={styles.center}>
        <Orb size={140} />
        <View style={{ height: 36 }} />
        <Title>{ended ? t.onboarding.closedTitle : t.waiting.title}</Title>
        <Txt style={[type.small, styles.text]} accessibilityLiveRegion="polite">
          {ended ?? t.waiting.text}
        </Txt>
      </View>
      <View style={styles.buttons}>
        {(ended || !registration) && <Button title={t.waiting.again} onPress={() => router.replace('/request')} />}
        <Button
          variant={ended || !registration ? 'ghost' : 'secondary'}
          title={t.waiting.haveCode}
          onPress={() => router.push('/code')}
        />
      </View>
    </Screen>
  );
}

const styles = StyleSheet.create({
  screen: { paddingHorizontal: 24 },
  center: { flex: 1, alignItems: 'center', justifyContent: 'center' },
  text: { textAlign: 'center', marginTop: 10, maxWidth: 320 },
  buttons: { gap: 6, marginBottom: 8 },
});
