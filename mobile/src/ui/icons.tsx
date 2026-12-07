import Svg, { Path, Rect } from 'react-native-svg';

import { colors } from '@/theme';

// Иконки из мудборда (линии 24×24).
export type IconName =
  | 'home'
  | 'tasks'
  | 'calendar'
  | 'menu'
  | 'mic'
  | 'upload'
  | 'back'
  | 'check'
  | 'close'
  | 'star'
  | 'more'
  | 'search'
  | 'play'
  | 'pause'
  | 'chevron';

type Fill = { filled?: boolean };

type Props = { name: IconName; size?: number; color?: string; strokeWidth?: number } & Fill;

export function Icon({ name, size = 22, color = colors.text, strokeWidth = 1.8, filled }: Props) {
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
      {name === 'star' && (
        <Path
          d="m12 3.5 2.6 5.3 5.9.9-4.3 4.1 1 5.8-5.2-2.7-5.2 2.7 1-5.8-4.3-4.1 5.9-.9z"
          {...common}
          fill={filled ? color : 'none'}
        />
      )}
      {name === 'more' && <Path d="M6 12h.01M12 12h.01M18 12h.01" {...common} strokeWidth={3} />}
      {name === 'search' && <Path d="M11 18a7 7 0 1 0 0-14 7 7 0 0 0 0 14zM20 20l-4-4" {...common} />}
      {name === 'play' && <Path d="M7 4v16l13-8z" fill={color} />}
      {name === 'pause' && <Path d="M7 5h3v14H7zM14 5h3v14h-3z" fill={color} />}
      {name === 'chevron' && <Path d="m9 6 6 6-6 6" {...common} />}
    </Svg>
  );
}
