/** Уровень микрофона (дБFS, от −160 до 0) → высота столбика 0..1. Тише −50 дБ — почти тишина. */
export function levelFromDb(db: number | undefined): number {
  if (db === undefined || !Number.isFinite(db)) return 0.04;
  return Math.min(1, Math.max(0.04, (db + 50) / 50));
}

/** 2:17, 12:05, 1:02:03. */
export function formatClock(ms: number): string {
  const total = Math.max(0, Math.floor(ms / 1000));
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  const pad = (n: number) => String(n).padStart(2, '0');
  return h > 0 ? `${h}:${pad(m)}:${pad(s)}` : `${pad(m)}:${pad(s)}`;
}

/** Имя файла записи с телефона: «Тихо 2026-12-07 14-05.m4a» (местное время, без двоеточий). */
export function recordingFilename(d: Date): string {
  const pad = (n: number) => String(n).padStart(2, '0');
  return `Тихо ${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}-${pad(d.getMinutes())}.m4a`;
}
