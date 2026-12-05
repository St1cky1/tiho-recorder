import { useEffect, useId, useState } from 'react';
import { AccessibilityInfo, Animated, Easing, StyleSheet, View, type ViewStyle } from 'react-native';
import Svg, { Defs, RadialGradient, Rect, Stop } from 'react-native-svg';

import { colors } from '@/theme';

import { Icon } from './icons';

type Props = { size: number; mic?: boolean; style?: ViewStyle };

// Сфера-логотип: два слоя радиальных пятен медленно поворачиваются навстречу друг другу.
// При «Уменьшении движения» стоит на месте.
export function Orb({ size, mic = false, style }: Props) {
  const reduceMotion = useReduceMotion();
  const [a] = useState(() => new Animated.Value(0));
  const [b] = useState(() => new Animated.Value(0));
  const id = useId().replace(/[^a-zA-Z0-9]/g, '');

  useEffect(() => {
    if (reduceMotion) return;
    const drift = (v: Animated.Value, ms: number) =>
      Animated.loop(
        Animated.sequence([
          Animated.timing(v, { toValue: 1, duration: ms, easing: Easing.inOut(Easing.sin), useNativeDriver: true }),
          Animated.timing(v, { toValue: 0, duration: ms, easing: Easing.inOut(Easing.sin), useNativeDriver: true }),
        ]),
      );
    const anim = Animated.parallel([drift(a, 9000), drift(b, 11000)]);
    anim.start();
    return () => anim.stop();
  }, [reduceMotion, a, b]);

  const layer = (v: Animated.Value, dir: 1 | -1): ViewStyle => ({
    position: 'absolute',
    left: -size * 0.3,
    top: -size * 0.3,
    width: size * 1.6,
    height: size * 1.6,
    transform: [
      { rotate: v.interpolate({ inputRange: [0, 1], outputRange: ['0deg', `${40 * dir}deg`] }) as unknown as string },
      { scale: v.interpolate({ inputRange: [0, 1], outputRange: [1, 1.08] }) as unknown as number },
    ],
  });

  return (
    // Тень — на внешнем слое: на iOS обрезка (overflow: hidden) гасит тень того же слоя.
    <View
      style={[styles.glow, { width: size, height: size, borderRadius: size / 2, shadowRadius: size * 0.25 }, style]}
    >
      <View style={[styles.orb, { borderRadius: size / 2 }]}>
        <Animated.View style={layer(a, 1)}>
          <Svg width="100%" height="100%" viewBox="0 0 100 100">
            <Defs>
              <Spot id={`${id}l`} cx="30%" cy="65%" r="45%" color={colors.lilac} />
              <Spot id={`${id}m`} cx="72%" cy="40%" r="45%" color={colors.mint} />
            </Defs>
            <Rect width="100" height="100" fill={`url(#${id}l)`} />
            <Rect width="100" height="100" fill={`url(#${id}m)`} />
          </Svg>
        </Animated.View>
        <Animated.View style={layer(b, -1)}>
          <Svg width="100%" height="100%" viewBox="0 0 100 100">
            <Defs>
              <Spot id={`${id}s`} cx="50%" cy="20%" r="40%" color={colors.sky} />
              <Spot id={`${id}w`} cx="30%" cy="25%" r="28%" color="#FFFFFF" opacity={0.7} />
            </Defs>
            <Rect width="100" height="100" fill={`url(#${id}s)`} />
            <Rect width="100" height="100" fill={`url(#${id}w)`} />
          </Svg>
        </Animated.View>
      </View>
      {mic && (
        <View style={styles.mic} pointerEvents="none">
          <Icon name="mic" size={size * 0.38} color={colors.onMint} strokeWidth={2.2} />
        </View>
      )}
    </View>
  );
}

function Spot({
  id,
  cx,
  cy,
  r,
  color,
  opacity = 1,
}: {
  id: string;
  cx: string;
  cy: string;
  r: string;
  color: string;
  opacity?: number;
}) {
  return (
    <RadialGradient id={id} cx={cx} cy={cy} r={r} fx={cx} fy={cy} gradientUnits="objectBoundingBox">
      <Stop offset="0" stopColor={color} stopOpacity={opacity} />
      <Stop offset="1" stopColor={color} stopOpacity={0} />
    </RadialGradient>
  );
}

function useReduceMotion(): boolean {
  const [reduce, setReduce] = useState(false);
  useEffect(() => {
    let alive = true;
    AccessibilityInfo.isReduceMotionEnabled().then((v) => alive && setReduce(v));
    const sub = AccessibilityInfo.addEventListener('reduceMotionChanged', setReduce);
    return () => {
      alive = false;
      sub.remove();
    };
  }, []);
  return reduce;
}

const styles = StyleSheet.create({
  orb: { ...StyleSheet.absoluteFill, overflow: 'hidden', backgroundColor: colors.orbBase },
  glow: {
    backgroundColor: colors.orbBase,
    shadowColor: colors.mint,
    shadowOpacity: 0.25,
    shadowOffset: { width: 0, height: 12 },
  },
  mic: { ...StyleSheet.absoluteFill, alignItems: 'center', justifyContent: 'center' },
});
