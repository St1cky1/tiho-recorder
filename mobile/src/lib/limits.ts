// Лимиты сервера из GET /health; до первого ответа — значения по умолчанию контракта.
export const limits = {
  maxUploadBytes: 100 * 1024 * 1024,
  maxDurationSeconds: 45 * 60,
};

export function setLimits(maxUploadBytes: number, maxDurationSeconds: number) {
  if (maxUploadBytes > 0) limits.maxUploadBytes = maxUploadBytes;
  if (maxDurationSeconds > 0) limits.maxDurationSeconds = maxDurationSeconds;
}
