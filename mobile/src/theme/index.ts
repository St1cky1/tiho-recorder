import { Platform, type TextStyle } from 'react-native';

// Палитра из docs/design/moodboard.html (тёмная тема). Светлая — позже.
export const colors = {
  bg: '#22313A',
  surface: '#2A3C44',
  surface2: '#30444E',
  line: '#3B525D',
  tabBar: '#1D2B32',
  text: '#FFFFFF',
  muted: '#96A7AF',
  mint: '#3ED598',
  mint2: '#7EF1B6',
  mintDeep: '#1A3B34',
  onMint: '#0E2A22',
  coral: '#FF575F',
  amber: '#FFC542',
  lilac: '#AE86DE',
  sky: '#69D1E4',
  orbBase: '#D5E8E4',
} as const;

export const mintGradient = [colors.mint, colors.mint2] as const;

export const radius = { sm: 10, md: 14, lg: 18, xl: 22, panel: 34 } as const;

export type Weight = 400 | 500 | 600 | 700 | 800;

// Manrope встроен в сборку (плагин expo-font). На iOS начертания различаются по PostScript-имени: семейство
// «Manrope» есть не у всех файлов. На Android — одно семейство «Manrope» с весами.
const iosNames: Record<Weight, string> = {
  400: 'Manrope-Regular',
  500: 'Manrope-Medium',
  600: 'Manrope-SemiBold',
  700: 'Manrope-Bold',
  800: 'Manrope-ExtraBold',
};

export function font(weight: Weight = 400): TextStyle {
  if (Platform.OS === 'ios') return { fontFamily: iosNames[weight] };
  if (Platform.OS === 'android')
    return { fontFamily: 'Manrope', fontWeight: String(weight) as TextStyle['fontWeight'] };
  return { fontWeight: String(weight) as TextStyle['fontWeight'] };
}

export const type = {
  h1: { ...font(800), fontSize: 24, lineHeight: 32, letterSpacing: -0.5, color: colors.text },
  h2: { ...font(800), fontSize: 22, letterSpacing: -0.2, color: colors.text },
  body: { ...font(500), fontSize: 15, lineHeight: 22, color: colors.text },
  small: { ...font(500), fontSize: 13, lineHeight: 19, color: colors.muted },
  label: { ...font(600), fontSize: 12, letterSpacing: 0.7, textTransform: 'uppercase', color: colors.muted },
} satisfies Record<string, TextStyle>;
