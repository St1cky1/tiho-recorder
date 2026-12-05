import * as Device from 'expo-device';
import { Platform } from 'react-native';

/** Имя устройства для списка сеансов («iPhone Маши»); на iOS 16+ без особого права — просто модель. */
export function deviceName(): string | undefined {
  return (Device.deviceName ?? Device.modelName ?? undefined)?.slice(0, 80);
}

export const platform: 'ios' | 'android' | undefined =
  Platform.OS === 'ios' || Platform.OS === 'android' ? Platform.OS : undefined;
