import { router } from 'expo-router';
import { useState } from 'react';
import { KeyboardAvoidingView, Platform, Pressable, ScrollView, StyleSheet, TextInput, View } from 'react-native';

import { call } from '@/api/client';
import { requestErrorText } from '@/auth/errors';
import { useSession } from '@/auth/session';
import { t } from '@/i18n/ru';
import { deviceName, platform } from '@/lib/device';
import { colors, font, radius, type } from '@/theme';
import { Icon } from '@/ui/icons';
import { Button, Notice, Screen, Title, Txt } from '@/ui/kit';

export default function RequestAccess() {
  const { api, setRegistration } = useSession();
  const [name, setName] = useState('');
  const [note, setNote] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const trimmed = name.trim();

  const submit = async () => {
    if (!trimmed || busy) return;
    setBusy(true);
    setError(null);
    try {
      const res = await call(
        api.POST('/api/v1/auth/registrations', {
          body: { display_name: trimmed, note: note.trim() || undefined, device_name: deviceName(), platform },
        }),
      );
      // Секрет опроса показывается один раз: сразу в SecureStore, потом на экран ожидания.
      await setRegistration({ id: res.registration_id, pollSecret: res.poll_secret });
      router.replace('/waiting');
    } catch (e) {
      setError(requestErrorText(e));
      setBusy(false);
    }
  };

  return (
    <Screen edges={['top', 'bottom']}>
      <KeyboardAvoidingView style={{ flex: 1 }} behavior={Platform.OS === 'ios' ? 'padding' : undefined}>
        <ScrollView contentContainerStyle={styles.content} keyboardShouldPersistTaps="handled">
          <Pressable
            onPress={() => router.back()}
            accessibilityRole="button"
            accessibilityLabel={t.common.back}
            hitSlop={12}
            style={styles.back}
          >
            <Icon name="back" color={colors.muted} />
          </Pressable>
          <Title>{t.request.title}</Title>
          <Txt style={[type.small, styles.hint]}>{t.request.hint}</Txt>

          <Txt style={type.label}>{t.request.name}</Txt>
          <TextInput
            testID="request-name"
            value={name}
            onChangeText={setName}
            maxLength={80}
            autoComplete="name"
            textContentType="name"
            returnKeyType="next"
            style={styles.input}
          />
          <Txt style={[type.label, { marginTop: 18 }]}>{t.request.note}</Txt>
          <TextInput
            testID="request-note"
            value={note}
            onChangeText={setNote}
            maxLength={300}
            multiline
            style={[styles.input, styles.note]}
          />
          {error && (
            <View style={{ marginTop: 16 }}>
              <Notice text={error} />
            </View>
          )}
        </ScrollView>
        <Button
          testID="request-submit"
          title={t.request.submit}
          onPress={submit}
          disabled={!trimmed}
          loading={busy}
          style={styles.submit}
        />
      </KeyboardAvoidingView>
    </Screen>
  );
}

const styles = StyleSheet.create({
  content: { paddingHorizontal: 20, paddingBottom: 24 },
  back: { paddingVertical: 10, alignSelf: 'flex-start' },
  hint: { marginTop: 6, marginBottom: 28 },
  input: {
    marginTop: 8,
    minHeight: 50,
    borderRadius: radius.md,
    backgroundColor: colors.surface2,
    color: colors.text,
    paddingHorizontal: 14,
    ...font(600),
    fontSize: 16,
  },
  note: { minHeight: 96, paddingTop: 14, textAlignVertical: 'top' },
  submit: { marginHorizontal: 20, marginBottom: 8 },
});
