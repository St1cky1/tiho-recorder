import * as Haptics from 'expo-haptics';
import { LinearGradient } from 'expo-linear-gradient';
import { useEffect, useState } from 'react';
import { Animated, Pressable, StyleSheet, Text, View } from 'react-native';

import { t } from '@/i18n/ru';
import { CODE_LENGTH } from '@/lib/code';
import { colors, font, mintGradient, radius } from '@/theme';

import { Icon } from './icons';

/** 8 ячеек группами по 4; `shake` меняется — ячейки вздрагивают (неверный код). */
export function CodeCells({ code, shake }: { code: string; shake: number }) {
  const [x] = useState(() => new Animated.Value(0));
  useEffect(() => {
    if (!shake) return;
    Animated.sequence(
      [10, -10, 7, -7, 0].map((v) => Animated.timing(x, { toValue: v, duration: 55, useNativeDriver: true })),
    ).start();
  }, [shake, x]);

  return (
    <Animated.View
      style={[styles.cells, { transform: [{ translateX: x }] }]}
      accessible
      accessibilityLabel={t.code.cells(code.length)}
      testID="code-cells"
    >
      {Array.from({ length: CODE_LENGTH }, (_, i) => {
        const digit = code[i];
        return (
          <View key={i} style={[styles.cellWrap, i === 4 && styles.groupGap]}>
            {digit !== undefined ? (
              <LinearGradient colors={mintGradient} start={{ x: 0, y: 0 }} end={{ x: 0, y: 1 }} style={styles.cell}>
                <Text style={[styles.cellText, { color: colors.onMint }]}>{digit}</Text>
              </LinearGradient>
            ) : (
              <View style={[styles.cell, styles.cellEmpty, i === code.length && styles.cursor]} />
            )}
          </View>
        );
      })}
    </Animated.View>
  );
}

const KEYS = ['1', '2', '3', '4', '5', '6', '7', '8', '9', '', '0', '⌫'] as const;

export function Keypad({
  onDigit,
  onErase,
  disabled,
}: {
  onDigit: (d: string) => void;
  onErase: () => void;
  disabled?: boolean;
}) {
  return (
    <View style={styles.keypad}>
      {KEYS.map((k, i) =>
        k === '' ? (
          <View key={i} style={styles.key} />
        ) : (
          <Pressable
            key={i}
            disabled={disabled}
            onPress={() => {
              void Haptics.selectionAsync().catch(() => undefined);
              if (k === '⌫') onErase();
              else onDigit(k);
            }}
            accessibilityRole="button"
            accessibilityLabel={k === '⌫' ? t.code.erase : t.code.digit(k)}
            testID={k === '⌫' ? 'key-erase' : `key-${k}`}
            style={({ pressed }) => [styles.key, pressed && styles.keyPressed]}
          >
            {k === '⌫' ? (
              <Icon name="back" size={24} color={colors.text} strokeWidth={2} />
            ) : (
              <Text style={styles.keyText}>{k}</Text>
            )}
          </Pressable>
        ),
      )}
    </View>
  );
}

const styles = StyleSheet.create({
  cells: { flexDirection: 'row', justifyContent: 'center' },
  cellWrap: { marginHorizontal: 4 },
  groupGap: { marginLeft: 18 },
  cell: { width: 34, height: 48, borderRadius: radius.sm, alignItems: 'center', justifyContent: 'center' },
  cellEmpty: { backgroundColor: colors.surface2 },
  cursor: { borderWidth: 2, borderColor: colors.mint },
  cellText: { ...font(800), fontSize: 22 },
  keypad: { flexDirection: 'row', flexWrap: 'wrap' },
  key: { width: '33.333%', height: 58, alignItems: 'center', justifyContent: 'center', borderRadius: radius.md },
  keyPressed: { backgroundColor: colors.surface2 },
  keyText: { ...font(600), fontSize: 24, color: colors.text },
});
