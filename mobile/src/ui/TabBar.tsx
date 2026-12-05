import type { BottomTabBarProps } from 'expo-router/js-tabs';
import { router } from 'expo-router';
import { Pressable, StyleSheet, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { t } from '@/i18n/ru';
import { colors, font } from '@/theme';

import { Icon, type IconName } from './icons';
import { Orb } from './Orb';
import { Txt } from './kit';

const tabs: Record<string, { icon: IconName; label: string }> = {
  home: { icon: 'home', label: t.tabs.home },
  tasks: { icon: 'tasks', label: t.tabs.tasks },
  calendar: { icon: 'calendar', label: t.tabs.calendar },
  menu: { icon: 'menu', label: t.tabs.menu },
};

// Нижнее меню: Главная · Задачи · [● запись] · Календарь · Меню. Сфера в центре — не вкладка,
// а экран записи поверх любого экрана.
export function TabBar({ state, navigateToTab }: BottomTabBarProps) {
  const insets = useSafeAreaInsets();
  const items = state.routes.map((route, i) => {
    const tab = tabs[route.name];
    if (!tab) return null;
    const focused = state.index === i;
    const color = focused ? colors.mint : colors.muted;
    return (
      <Pressable
        key={route.key}
        testID={`tab-${route.name}`}
        accessibilityRole="tab"
        accessibilityState={{ selected: focused }}
        accessibilityLabel={tab.label}
        style={styles.item}
        onPress={() => {
          if (!focused) navigateToTab(route.key);
        }}
      >
        <Icon name={tab.icon} color={color} />
        <Txt style={[styles.label, { color }]}>{tab.label}</Txt>
      </Pressable>
    );
  });
  const half = Math.ceil(items.length / 2);

  return (
    <View style={[styles.bar, { paddingBottom: Math.max(insets.bottom, 8) }]}>
      {items.slice(0, half)}
      <View style={styles.item}>
        <Pressable
          testID="tab-record"
          accessibilityRole="button"
          accessibilityLabel={t.tabs.record}
          onPress={() => router.push('/record')}
          style={styles.fab}
        >
          <Orb size={58} mic />
        </Pressable>
      </View>
      {items.slice(half)}
    </View>
  );
}

const styles = StyleSheet.create({
  bar: { flexDirection: 'row', backgroundColor: colors.tabBar, paddingTop: 10 },
  item: { flex: 1, alignItems: 'center', gap: 4 },
  label: { ...font(600), fontSize: 10 },
  fab: { marginTop: -34, borderRadius: 40, borderWidth: 5, borderColor: colors.bg },
});
