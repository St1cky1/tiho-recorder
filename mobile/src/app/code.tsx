import { router } from 'expo-router';
import { useState } from 'react';
import { Pressable, StyleSheet, TextInput, View } from 'react-native';

import { ApiError, call } from '@/api/client';
import { codeErrorText } from '@/auth/errors';
import { useSession } from '@/auth/session';
import { canChangeServer, normalizeServerUrl } from '@/config';
import { t } from '@/i18n/ru';
import { erase, isComplete, pressDigit } from '@/lib/code';
import { deviceName, platform } from '@/lib/device';
import { colors, font, radius, type } from '@/theme';
import { CodeCells, Keypad } from '@/ui/CodeInput';
import { Icon } from '@/ui/icons';
import { Button, Notice, Screen, Title, Txt } from '@/ui/kit';

export default function CodeScreen() {
  const { api, signIn, state } = useSession();
  const [code, setCode] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(state.status === 'signedOut' ? state.notice : null);
  const [shake, setShake] = useState(0);

  const submit = async (value: string) => {
    if (!isComplete(value) || busy) return;
    setBusy(true);
    setError(null);
    try {
      const session = await call(
        api.POST('/api/v1/auth/sessions', {
          body: { code: value, client: 'native', device_name: deviceName(), platform },
        }),
      );
      await signIn(session); // охрана маршрутов сама уведёт на главную
    } catch (e) {
      setError(codeErrorText(e));
      if (e instanceof ApiError && (e.code === 'code_invalid' || e.code === 'validation_error')) {
        setShake((n) => n + 1);
        setCode('');
      }
      setBusy(false);
    }
  };

  const onDigit = (d: string) => {
    const next = pressDigit(code, d);
    setCode(next);
    if (next !== code && isComplete(next)) void submit(next);
  };

  return (
    <Screen edges={['top', 'bottom']} style={styles.screen}>
      <Pressable
        onPress={() => (router.canGoBack() ? router.back() : router.replace('/onboarding'))}
        accessibilityRole="button"
        accessibilityLabel={t.common.back}
        hitSlop={12}
        style={styles.back}
      >
        <Icon name="back" color={colors.muted} />
      </Pressable>
      <Title>{t.code.title}</Title>
      <Txt style={[type.small, styles.hint]}>{t.code.hint}</Txt>

      <View style={styles.cells}>
        <CodeCells code={code} shake={shake} />
      </View>
      {error && <Notice text={error} />}
      {canChangeServer && <ServerField />}

      <View style={{ flex: 1 }} />
      <Keypad onDigit={onDigit} onErase={() => setCode(erase)} disabled={busy} />
      <Button
        testID="code-submit"
        title={t.code.submit}
        onPress={() => submit(code)}
        disabled={!isComplete(code)}
        loading={busy}
        style={styles.submit}
      />
    </Screen>
  );
}

// Только в сборке для разработки: адрес api (симулятор — localhost, телефон — LAN-адрес Mac).
function ServerField() {
  const { serverUrl, setServerUrl } = useSession();
  const [editing, setEditing] = useState(false);
  const [value, setValue] = useState(serverUrl);
  const valid = normalizeServerUrl(value);

  if (!editing) {
    return (
      <Pressable onPress={() => setEditing(true)} style={styles.server} testID="server-edit">
        <Txt style={type.small}>
          {t.code.server}: <Txt style={[type.small, { color: colors.text }]}>{serverUrl}</Txt>
        </Txt>
      </Pressable>
    );
  }
  return (
    <View style={[styles.server, styles.serverEdit]}>
      <TextInput
        value={value}
        onChangeText={setValue}
        autoCapitalize="none"
        autoCorrect={false}
        keyboardType="url"
        style={styles.serverInput}
        placeholderTextColor={colors.muted}
        testID="server-input"
      />
      <Button
        title={t.code.serverSave}
        variant="secondary"
        disabled={!valid}
        style={{ alignSelf: 'auto', height: 40, paddingHorizontal: 14 }}
        onPress={async () => {
          if (!valid) return;
          await setServerUrl(valid);
          setEditing(false);
        }}
      />
    </View>
  );
}

const styles = StyleSheet.create({
  screen: { paddingHorizontal: 20 },
  back: { paddingVertical: 10, alignSelf: 'flex-start' },
  hint: { marginTop: 6, marginBottom: 28 },
  cells: { marginBottom: 20 },
  submit: { marginTop: 10, marginBottom: 8 },
  server: { marginTop: 14, paddingVertical: 6 },
  serverEdit: { flexDirection: 'row', alignItems: 'center', gap: 8 },
  serverInput: {
    flex: 1,
    height: 40,
    borderRadius: radius.sm,
    backgroundColor: colors.surface2,
    color: colors.text,
    paddingHorizontal: 12,
    ...font(500),
    fontSize: 14,
  },
});
