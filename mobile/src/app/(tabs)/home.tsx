import { router } from 'expo-router';
import { Pressable, ScrollView, StyleSheet, View } from 'react-native';

import { useSession } from '@/auth/session';
import { t } from '@/i18n/ru';
import { formatToday } from '@/lib/dates';
import { colors, font, radius, type } from '@/theme';
import { Icon } from '@/ui/icons';
import { Orb } from '@/ui/Orb';
import { Screen, Title, Txt } from '@/ui/kit';

export default function Home() {
  const { state } = useSession();
  const name = state.status === 'signedIn' ? state.me?.display_name : undefined;

  return (
    <Screen>
      <ScrollView contentContainerStyle={styles.content}>
        <View>
          <Txt style={type.small}>{formatToday(new Date())}</Txt>
          <Title>{name ? t.home.hello(name) : t.tabs.home}</Title>
        </View>

        <Pressable
          testID="home-record"
          accessibilityRole="button"
          accessibilityLabel={t.home.heroTitle}
          onPress={() => router.push('/record')}
          style={({ pressed }) => [styles.hero, pressed && { opacity: 0.9 }]}
        >
          <Orb size={64} mic />
          <View style={{ flex: 1 }}>
            <Txt style={styles.heroTitle}>{t.home.heroTitle}</Txt>
            <Txt style={[type.small, { fontSize: 12, lineHeight: 17 }]}>{t.home.heroText}</Txt>
          </View>
        </Pressable>

        {/* Загрузка файла — шаг 6b. */}
        <View style={[styles.upload, { opacity: 0.5 }]} accessibilityState={{ disabled: true }}>
          <Icon name="upload" size={18} color={colors.mint} strokeWidth={2} />
          <Txt style={styles.uploadText}>{t.home.upload}</Txt>
          <Txt style={[type.small, { marginLeft: 'auto', fontSize: 12 }]}>{t.home.uploadFormats}</Txt>
        </View>

        <Txt style={type.label}>{t.home.recent}</Txt>
        <View style={styles.empty}>
          <Txt style={[type.small, { textAlign: 'center' }]}>{t.home.empty}</Txt>
        </View>
      </ScrollView>
    </Screen>
  );
}

const styles = StyleSheet.create({
  content: { padding: 16, paddingTop: 8, gap: 14 },
  hero: {
    backgroundColor: colors.surface,
    borderRadius: radius.xl,
    padding: 18,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 16,
  },
  heroTitle: { ...font(700), fontSize: 16, marginBottom: 4 },
  upload: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 10,
    backgroundColor: colors.surface,
    borderWidth: 1,
    borderStyle: 'dashed',
    borderColor: colors.line,
    borderRadius: radius.lg,
    paddingVertical: 14,
    paddingHorizontal: 14,
  },
  uploadText: { ...font(600), fontSize: 13 },
  empty: { backgroundColor: colors.surface, borderRadius: radius.lg, padding: 24 },
});
