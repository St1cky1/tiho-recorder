import { useFocusEffect } from 'expo-router';
import { useCallback, useState } from 'react';
import { Alert, ScrollView, StyleSheet, View } from 'react-native';

import { call, type Schemas } from '@/api/client';
import { commonErrorText } from '@/auth/errors';
import { useSession } from '@/auth/session';
import { t } from '@/i18n/ru';
import { formatWhen } from '@/lib/dates';
import { colors, font, radius, type } from '@/theme';
import { Button, Notice, Screen, Title, Txt } from '@/ui/kit';

type DeviceSession = Schemas['DeviceSession'];

// Пока коротко: профиль, устройства, выход (остальное — позже).
export default function Menu() {
  const { api, state, signOut } = useSession();
  const me = state.status === 'signedIn' ? state.me : null;
  const [devices, setDevices] = useState<DeviceSession[] | null>(null);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      const res = await call(api.GET('/api/v1/me/sessions'));
      setDevices(res.items);
      setError(null);
    } catch (e) {
      setError(commonErrorText(e));
    }
  }, [api]);

  useFocusEffect(
    useCallback(() => {
      void load();
    }, [load]),
  );

  const disconnect = async (id: string) => {
    try {
      await call(api.DELETE('/api/v1/me/sessions/{session_id}', { params: { path: { session_id: id } } }));
      await load();
    } catch (e) {
      setError(commonErrorText(e));
    }
  };

  const confirmSignOut = () =>
    Alert.alert(t.menu.signOutTitle, t.menu.signOutConfirm, [
      { text: t.menu.cancel, style: 'cancel' },
      { text: t.menu.signOut, style: 'destructive', onPress: () => void signOut() },
    ]);

  return (
    <Screen>
      <ScrollView contentContainerStyle={styles.content}>
        <Title>{t.menu.title}</Title>

        <Txt style={type.label}>{t.menu.profile}</Txt>
        <View style={styles.card}>
          <Txt style={styles.name}>{me?.display_name ?? '—'}</Txt>
          <Txt style={type.small}>
            {t.menu.timezone}: {me?.timezone ?? '—'}
          </Txt>
        </View>

        <Txt style={type.label}>{t.menu.devices}</Txt>
        {error && <Notice text={error} />}
        <View style={styles.card}>
          {devices?.map((d, i) => (
            <View key={d.id} style={[styles.device, i > 0 && styles.divider]} testID="device-row">
              <View style={{ flex: 1 }}>
                <Txt style={styles.deviceName}>{d.device_name ?? d.platform ?? '—'}</Txt>
                <Txt style={[type.small, { fontSize: 12 }]}>
                  {d.current ? t.menu.thisDevice : t.menu.lastUsed(formatWhen(d.last_used_at))}
                </Txt>
              </View>
              {!d.current && (
                <Button
                  variant="ghost"
                  title={t.menu.disconnect}
                  onPress={() => disconnect(d.id)}
                  style={{ alignSelf: 'auto', height: 36 }}
                />
              )}
            </View>
          ))}
        </View>

        <Button testID="sign-out" variant="secondary" title={t.menu.signOutButton} onPress={confirmSignOut} />
      </ScrollView>
    </Screen>
  );
}

const styles = StyleSheet.create({
  content: { padding: 16, paddingTop: 20, paddingBottom: 48, gap: 12 },
  card: { backgroundColor: colors.surface, borderRadius: radius.lg, padding: 16, gap: 4 },
  name: { ...font(700), fontSize: 17 },
  device: { flexDirection: 'row', alignItems: 'center', paddingVertical: 8 },
  divider: { borderTopWidth: StyleSheet.hairlineWidth, borderTopColor: colors.line },
  deviceName: { ...font(600), fontSize: 14 },
});
