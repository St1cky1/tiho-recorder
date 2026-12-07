/** Ключ дня по локальному времени телефона: «2026-12-04». */
export function dayKey(d: Date): string {
  const p = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
}

/** Недели месяца, с понедельника; соседние дни в первой и последней неделе тоже входят. */
export function monthGrid(year: number, month: number): Date[][] {
  const first = new Date(year, month, 1);
  const shift = (first.getDay() + 6) % 7; // пн = 0
  const start = new Date(year, month, 1 - shift);
  const last = new Date(year, month + 1, 0);
  const weeks: Date[][] = [];
  for (let d = start; d <= last;) {
    const week: Date[] = [];
    for (let i = 0; i < 7; i++) {
      week.push(d);
      d = new Date(d.getFullYear(), d.getMonth(), d.getDate() + 1);
    }
    weeks.push(week);
  }
  return weeks;
}

/** Границы сетки месяца для запроса: [первый день сетки 00:00, день после последнего). */
export function gridRange(year: number, month: number): { from: Date; to: Date } {
  const weeks = monthGrid(year, month);
  const lastDay = weeks.at(-1)!.at(-1)!;
  return {
    from: weeks[0]![0]!,
    to: new Date(lastDay.getFullYear(), lastDay.getMonth(), lastDay.getDate() + 1),
  };
}

export const addMonths = (year: number, month: number, n: number) => {
  const d = new Date(year, month + n, 1);
  return { year: d.getFullYear(), month: d.getMonth() };
};
