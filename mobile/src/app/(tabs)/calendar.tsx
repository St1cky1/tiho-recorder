import { StyleSheet, View } from 'react-native';

import { t } from '@/i18n/ru';
import { colors, radius, type } from '@/theme';
import { Screen, Title, Txt } from '@/ui/kit';

// Заглушка до шага 6d.
export default function Calendar() {
  return (
    <Screen style={styles.screen}>
      <Title>{t.calendar.title}</Title>
      <View style={styles.empty}>
        <Txt style={[type.small, { textAlign: 'center' }]}>{t.calendar.soon}</Txt>
      </View>
    </Screen>
  );
}

const styles = StyleSheet.create({
  screen: { padding: 16, paddingTop: 20, gap: 14 },
  empty: { backgroundColor: colors.surface, borderRadius: radius.lg, padding: 24 },
});
