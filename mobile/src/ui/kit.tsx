import { LinearGradient } from 'expo-linear-gradient';
import type { ReactNode } from 'react';
import { ActivityIndicator, Pressable, StyleSheet, Text, type TextProps, View, type ViewStyle } from 'react-native';
import { SafeAreaView, type Edge } from 'react-native-safe-area-context';

import { colors, font, mintGradient, radius, type } from '@/theme';

/** Текст со встроенным Manrope по умолчанию. */
export function Txt({ style, ...rest }: TextProps) {
  return <Text {...rest} style={[type.body, style]} />;
}

export function Screen({
  children,
  edges = ['top'],
  style,
}: {
  children: ReactNode;
  edges?: Edge[];
  style?: ViewStyle;
}) {
  return (
    <SafeAreaView edges={edges} style={[styles.screen, style]}>
      {children}
    </SafeAreaView>
  );
}

/** Заголовок экрана с мятной точкой: «Задачи.» */
export function Title({ children }: { children: string }) {
  return (
    <Txt style={type.h1} accessibilityRole="header">
      {children}
      <Txt style={[type.h1, { color: colors.mint }]}>.</Txt>
    </Txt>
  );
}

type ButtonVariant = 'primary' | 'secondary' | 'ghost' | 'dark' | 'onMint';

type ButtonProps = {
  title: string;
  onPress: () => void;
  variant?: ButtonVariant;
  disabled?: boolean;
  loading?: boolean;
  style?: ViewStyle;
  testID?: string;
};

const labelColor: Record<ButtonVariant, string> = {
  primary: colors.onMint,
  secondary: colors.text,
  ghost: colors.mint,
  dark: colors.mint,
  onMint: colors.onMint,
};

export function Button({ title, onPress, variant = 'primary', disabled, loading, style, testID }: ButtonProps) {
  const inactive = disabled || loading;
  const content = loading ? (
    <ActivityIndicator color={labelColor[variant]} />
  ) : (
    <Text style={[styles.btnLabel, { color: labelColor[variant] }]}>{title}</Text>
  );
  return (
    <Pressable
      testID={testID}
      onPress={onPress}
      disabled={inactive}
      accessibilityRole="button"
      accessibilityLabel={title}
      accessibilityState={{ disabled: !!inactive, busy: !!loading }}
      style={({ pressed }) => [
        styles.btn,
        variantStyle[variant],
        { opacity: disabled ? 0.45 : pressed ? 0.85 : 1 },
        style,
      ]}
    >
      {variant === 'primary' ? (
        <LinearGradient colors={mintGradient} start={{ x: 0, y: 0 }} end={{ x: 1, y: 0 }} style={styles.btnFill}>
          {content}
        </LinearGradient>
      ) : (
        content
      )}
    </Pressable>
  );
}

const variantStyle: Record<ButtonVariant, ViewStyle> = {
  primary: {},
  secondary: { backgroundColor: colors.surface2 },
  ghost: {},
  dark: { backgroundColor: colors.onMint },
  onMint: {},
};

export function Notice({ text, tone = 'error' }: { text: string; tone?: 'error' | 'info' }) {
  return (
    <View
      style={[styles.notice, tone === 'error' ? styles.noticeError : null]}
      accessibilityLiveRegion="polite"
      accessibilityRole={tone === 'error' ? 'alert' : 'text'}
    >
      <Txt style={[type.small, { color: tone === 'error' ? colors.coral : colors.muted }]}>{text}</Txt>
    </View>
  );
}

const styles = StyleSheet.create({
  screen: { flex: 1, backgroundColor: colors.bg },
  btn: {
    height: 52,
    borderRadius: radius.md,
    overflow: 'hidden',
    alignItems: 'center',
    justifyContent: 'center',
    alignSelf: 'stretch',
  },
  btnFill: { ...StyleSheet.absoluteFill, alignItems: 'center', justifyContent: 'center' },
  btnLabel: { ...font(700), fontSize: 15 },
  notice: { borderRadius: radius.md, paddingVertical: 10, paddingHorizontal: 14, backgroundColor: colors.surface },
  noticeError: { backgroundColor: 'rgba(255,87,95,0.12)' },
});
