import Svg, { Path, Rect } from 'react-native-svg';

import { colors } from '@/theme';

// Иконки из мудборда (линии 24×24).
export type IconName = 'home' | 'tasks' | 'calendar' | 'menu' | 'mic' | 'upload' | 'back' | 'check' | 'close';

type Props = { name: IconName; size?: number; color?: string; strokeWidth?: number };

export function Icon({ name, size = 22, color = colors.text, strokeWidth = 1.8 }: Props) {
  const common = { stroke: color, strokeWidth, strokeLinecap: 'round' as const, strokeLinejoin: 'round' as const };
  return (
    <Svg width={size} height={size} viewBox="0 0 24 24" fill="none">
      {name === 'home' && <Path d="M4 11 12 4l8 7v9h-5v-6H9v6H4z" {...common} />}
      {name === 'tasks' && <Path d="m4 7 2 2 3-4M12 7h8M4 15l2 2 3-4M12 15h8" {...common} />}
      {name === 'calendar' && (
        <>
          <Rect x={4} y={5} width={16} height={15} rx={3} {...common} />
          <Path d="M4 10h16M9 3v4M15 3v4" {...common} />
        </>
      )}
      {name === 'menu' && <Path d="M5 7h14M5 12h14M5 17h14" {...common} />}
      {name === 'mic' && (
        <>
          <Rect x={9} y={3} width={6} height={11} rx={3} {...common} />
          <Path d="M5 11a7 7 0 0 0 14 0M12 18v3" {...common} />
        </>
      )}
      {name === 'upload' && <Path d="M12 16V4M7 9l5-5 5 5M4 17v3h16v-3" {...common} />}
      {name === 'back' && <Path d="M15 5 8 12l7 7" {...common} />}
      {name === 'check' && <Path d="m5 12 4 4L19 6" {...common} />}
      {name === 'close' && <Path d="M6 6l12 12M18 6 6 18" {...common} />}
    </Svg>
  );
}
