import { addMonths, dayKey, gridRange, monthGrid } from '@/calendar/month';
import { MAX_REMINDERS, planReminders } from '@/reminders/plan';
import { dueOn, groupByRecording, matches, type Task } from '@/tasks/model';

const R1 = '00000000-0000-4000-8000-0000000000a1';
const R2 = '00000000-0000-4000-8000-0000000000a2';

let n = 0;
const task = (over: Partial<Task> = {}): Task => ({
  id: `00000000-0000-4000-8000-${String(++n).padStart(12, '0')}`,
  recording_id: R1,
  recording_title: 'Планы на поездку',
  text: 'Купить билеты',
  evidence: '',
  due_hint: '',
  due_at: null,
  due_has_time: false,
  segment_start: null,
  status: 'accepted',
  created_at: '2026-12-07T08:00:00Z',
  ...over,
});

describe('task filters and groups', () => {
  test('«Все» hides dismissed; other filters match the status exactly', () => {
    const s = task({ status: 'suggested' });
    const a = task({ status: 'accepted' });
    const d = task({ status: 'done' });
    const x = task({ status: 'dismissed' });
    expect([s, a, d, x].filter((t) => matches(t, 'all'))).toEqual([s, a, d]);
    expect([s, a, d, x].filter((t) => matches(t, 'suggested'))).toEqual([s]);
    expect([s, a, d, x].filter((t) => matches(t, 'accepted'))).toEqual([a]);
  });

  test('groups keep the order of first appearance; done tasks go last inside a group', () => {
    const a1 = task({ status: 'done', text: 'a1' });
    const b1 = task({ recording_id: R2, recording_title: 'Ремонт', text: 'b1' });
    const a2 = task({ text: 'a2' });
    const a3 = task({ status: 'suggested', text: 'a3' });
    const groups = groupByRecording([a1, b1, a2, a3]);
    expect(groups.map((g) => g.title)).toEqual(['Планы на поездку', 'Ремонт']);
    expect(groups[0]!.tasks.map((t) => t.text)).toEqual(['a2', 'a3', 'a1']);
    expect(groups[1]!.tasks.map((t) => t.text)).toEqual(['b1']);
  });

  test('due on a day: 09:00 without time, the chosen local time otherwise', () => {
    const day = new Date(2026, 11, 20);
    expect(dueOn(day, null)).toEqual({ due_at: new Date(2026, 11, 20, 9, 0).toISOString(), due_has_time: false });
    expect(dueOn(day, { h: 18, m: 30 })).toEqual({
      due_at: new Date(2026, 11, 20, 18, 30).toISOString(),
      due_has_time: true,
    });
  });
});

describe('month grid', () => {
  test('weeks start on Monday and include neighbour days', () => {
    // 1 декабря 2026 — вторник, 31-е — четверг.
    const weeks = monthGrid(2026, 11);
    expect(weeks).toHaveLength(5);
    expect(weeks.every((w) => w.length === 7)).toBe(true);
    expect(dayKey(weeks[0]![0]!)).toBe('2026-11-30');
    expect(dayKey(weeks[4]![6]!)).toBe('2027-01-03');
    expect(weeks.flat().every((d, i) => d.getDay() === (i + 1) % 7)).toBe(true);
  });

  test('a month starting on Monday has no leading days', () => {
    // 1 февраля 2027 — понедельник, 28 дней — ровно 4 недели.
    const weeks = monthGrid(2027, 1);
    expect(weeks).toHaveLength(4);
    expect(dayKey(weeks[0]![0]!)).toBe('2027-02-01');
  });

  test('grid range covers the whole grid, end exclusive', () => {
    const { from, to } = gridRange(2026, 11);
    expect(from).toEqual(new Date(2026, 10, 30));
    expect(to).toEqual(new Date(2027, 0, 4));
  });

  test('month arithmetic crosses years', () => {
    expect(addMonths(2026, 11, 1)).toEqual({ year: 2027, month: 0 });
    expect(addMonths(2027, 0, -1)).toEqual({ year: 2026, month: 11 });
  });
});

describe('reminder plan', () => {
  const now = new Date('2026-12-07T10:00:00Z');
  const body = (t: Task) => `из «${t.recording_title}»`;

  test('only accepted tasks with a future due, nearest first', () => {
    const later = task({ due_at: '2026-12-20T08:00:00Z', segment_start: 41, text: 'later' });
    const soon = task({ due_at: '2026-12-08T08:00:00Z', text: 'soon' });
    const past = task({ due_at: '2026-12-06T08:00:00Z' });
    const noDue = task({});
    const suggested = task({ status: 'suggested', due_at: '2026-12-09T08:00:00Z' });
    const done = task({ status: 'done', due_at: '2026-12-09T08:00:00Z' });
    const plan = planReminders([later, soon, past, noDue, suggested, done], now, body);
    expect(plan.map((r) => r.title)).toEqual(['soon', 'later']);
    expect(plan[1]).toEqual({
      identifier: `task-${later.id}`,
      at: new Date('2026-12-20T08:00:00Z'),
      title: 'later',
      body: 'из «Планы на поездку»',
      data: { recordingId: R1, taskId: later.id, t: 41 },
    });
  });

  test('keeps under the iOS limit of pending notifications', () => {
    const many = Array.from({ length: 80 }, (_, i) =>
      task({ due_at: new Date(now.getTime() + (80 - i) * 3_600_000).toISOString() }),
    );
    const plan = planReminders(many, now, body);
    expect(plan).toHaveLength(MAX_REMINDERS);
    expect(plan[0]!.at.getTime()).toBe(now.getTime() + 3_600_000);
  });
});
