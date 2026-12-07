import type { ReactNode } from 'react';
import { KeyboardAvoidingView, Modal, Platform, Pressable, StyleSheet, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { colors, font, radius } from '@/theme';

import { Txt } from './kit';

export type SheetItem = {
  label: string;
  onPress: () => void;
  tone?: 'danger';
  hint?: string;
  disabled?: boolean;
  testID?: string;
  selected?: boolean;
};

/** Нижняя панель: список действий или своё содержимое (форма). Закрывается тапом мимо и «Отмена». */
export function Sheet({
  visible,
  onClose,
  title,
  items,
  children,
}: {
  visible: boolean;
  onClose: () => void;
  title?: string;
  items?: SheetItem[];
  children?: ReactNode;
}) {
  const insets = useSafeAreaInsets();
  return (
    <Modal visible={visible} transparent animationType="slide" onRequestClose={onClose}>
      <KeyboardAvoidingView behavior={Platform.OS === 'ios' ? 'padding' : undefined} style={styles.fill}>
        <Pressable style={styles.backdrop} onPress={onClose} accessibilityLabel="Закрыть" />
        <View style={[styles.panel, { paddingBottom: insets.bottom + 12 }]}>
          {!!title && <Txt style={styles.title}>{title}</Txt>}
          {items?.map((it) => (
            <Pressable
              key={it.label}
              testID={it.testID}
              disabled={it.disabled}
              accessibilityRole="button"
              accessibilityState={{ disabled: !!it.disabled, selected: !!it.selected }}
              onPress={() => {
                onClose();
                it.onPress();
              }}
              style={({ pressed }) => [styles.item, pressed && { backgroundColor: colors.surface2 }]}
            >
              <Txt
                style={[
                  styles.itemText,
                  it.tone === 'danger' && { color: colors.coral },
                  it.selected && { color: colors.mint },
                  it.disabled && { color: colors.muted },
                ]}
              >
                {it.label}
              </Txt>
              {!!it.hint && <Txt style={styles.hint}>{it.hint}</Txt>}
            </Pressable>
          ))}
          {children}
          {!children && (
            <Pressable onPress={onClose} accessibilityRole="button" style={styles.item}>
              <Txt style={[styles.itemText, { color: colors.muted }]}>Отмена</Txt>
            </Pressable>
          )}
        </View>
      </KeyboardAvoidingView>
    </Modal>
  );
}

const styles = StyleSheet.create({
  fill: { flex: 1, justifyContent: 'flex-end' },
  backdrop: { ...StyleSheet.absoluteFill, backgroundColor: 'rgba(0,0,0,0.45)' },
  panel: {
    backgroundColor: colors.surface,
    borderTopLeftRadius: radius.xl,
    borderTopRightRadius: radius.xl,
    paddingTop: 12,
    paddingHorizontal: 8,
  },
  title: { ...font(700), fontSize: 13, color: colors.muted, paddingHorizontal: 12, paddingVertical: 8 },
  item: { paddingVertical: 14, paddingHorizontal: 12, borderRadius: radius.lg },
  itemText: { ...font(600), fontSize: 16 },
  hint: { fontSize: 12, color: colors.muted, marginTop: 2 },
});
