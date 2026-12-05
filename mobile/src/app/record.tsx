import { router } from 'expo-router';
import { Pressable, StyleSheet, View } from 'react-native';

import { t } from '@/i18n/ru';
import { colors, type } from '@/theme';
import { Icon } from '@/ui/icons';
import { Orb } from '@/ui/Orb';
import { Screen, Title, Txt } from '@/ui/kit';

// Заглушка экрана записи: сама запись — шаг 6b.
export default function Record() {
  return (
    <Screen edges={['top', 'bottom']} style={styles.screen}>
      <Pressable
        onPress={() => router.back()}
        accessibilityRole="button"
        accessibilityLabel={t.record.close}
        hitSlop={12}
        style={styles.close}
      >
        <Icon name="close" color={colors.muted} />
      </Pressable>
      <View style={styles.center}>
        <Orb size={160} mic />
        <View style={{ height: 32 }} />
        <Title>{t.record.title}</Title>
        <Txt style={[type.small, { textAlign: 'center', marginTop: 8 }]}>{t.record.soon}</Txt>
      </View>
    </Screen>
  );
}

const styles = StyleSheet.create({
  screen: { paddingHorizontal: 20 },
  close: { paddingVertical: 10, alignSelf: 'flex-start' },
  center: { flex: 1, alignItems: 'center', justifyContent: 'center' },
});
