// Разбор на настоящих Postgres и S3: приём, задачи и идеи, переразбор, отказы. Все данные вымышленные.
package usecase_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/St1cky1/tiho-recorder/backend/internal/api/domain"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/usecase"
	"github.com/St1cky1/tiho-recorder/backend/internal/events"
)

// queues — брокер для GET /models и переразбора: у каких очередей есть обработчики.
type queues map[string]int

func (q queues) Consumers(_ context.Context, queue string) (int, error) { return q[queue], nil }

type analysisEnv struct {
	*procEnv
	a *usecase.Analyses
	q queues
}

func newAnalysisEnv(t *testing.T) *analysisEnv {
	t.Helper()
	e := newProcEnv(t)
	q := queues{events.AnalysisQueue("fast"): 1}
	return &analysisEnv{procEnv: e, q: q, a: usecase.NewAnalyses(e.store, q, []string{"fast", "smart"}, nil)}
}

// transcribed — запись прошла распознавание и ждёт разбора (версия 1).
func (e *analysisEnv) transcribed(t *testing.T, p domain.Principal, name string, seed byte) domain.Recording {
	t.Helper()
	rec := e.upload(t, p, name, audio(1000, seed))
	ev := e.produce(t, rec, 1,
		events.Segment{Start: 0, End: 5, Text: "Завтра купить хлеб и молоко."},
		events.Segment{Start: 5, End: 41, Text: "В пятницу позвонить маме насчёт дачи."},
	)
	if err := e.p.STTCompleted(e.ctx, msgID(events.STTCompleted, rec, 1), ev); err != nil {
		t.Fatal(err)
	}
	return rec
}

// analyze кладёт в S3 разбор, как это сделал бы pipeline, и возвращает событие analysis.completed.
func (e *analysisEnv) analyze(t *testing.T, rec domain.Recording, version int, art events.AnalysisArtifact) events.AnalysisResult {
	t.Helper()
	key := events.DerivedPrefix(rec.UserID, rec.ID, version) + "analysis.json"
	body, _ := json.Marshal(art)
	if err := e.writer.Put(e.ctx, key, body, "application/json"); err != nil {
		t.Fatal(err)
	}
	return events.AnalysisResult{RecordingID: rec.ID, UserID: rec.UserID, Version: version, AnalysisKey: key, CompletedAt: time.Now()}
}

func artifact(tasks ...events.AnalysisTask) events.AnalysisArtifact {
	return events.AnalysisArtifact{
		Title: "Покупки и звонок маме", Category: "Личное", Summary: "Нужно купить продукты и обсудить дачу с мамой.",
		KeyPoints: []string{"Продукты на завтра", "Звонок в пятницу"}, Ideas: []string{"Составить список покупок заранее"},
		Uncertainties: []string{}, Tasks: tasks, Model: "fake-llm-7b", ModelPreset: "fast",
	}
}

func task(text string, due *time.Time, segment float64) events.AnalysisTask {
	return events.AnalysisTask{Text: text, Evidence: "«" + text + "»", DueHint: "в пятницу", DueAt: due, DueHasTime: false, SegmentStart: &segment}
}

func TestAnalysisCompletes(t *testing.T) {
	e := newAnalysisEnv(t)
	p := e.principal(t, "Маша")
	rec := e.transcribed(t, p, "Голосовая 12.m4a", 1)
	friday := time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC)

	ev := e.analyze(t, rec, 1, artifact(task("Купить хлеб и молоко", nil, 0), task("Позвонить маме", &friday, 5)))
	if err := e.p.AnalysisCompleted(e.ctx, msgID(events.AnalysisCompleted, rec, 1), ev); err != nil {
		t.Fatal(err)
	}
	d, err := e.r.Get(e.ctx, p, rec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if d.Status != domain.StatusReady || d.Title != "Покупки и звонок маме" || d.Category != "Личное" || d.ModelPreset != "fast" {
		t.Fatalf("ready = %+v", d.Recording)
	}
	if a := d.Analysis; a == nil || a.Model != "fake-llm-7b" || len(a.KeyPoints) != 2 || len(a.Ideas) != 1 || a.Uncertainties == nil {
		t.Fatalf("analysis = %+v", d.Analysis)
	}
	if len(d.Tasks) != 2 || d.Tasks[0].Text != "Купить хлеб и молоко" || d.Tasks[1].Status != domain.TaskSuggested ||
		!d.Tasks[1].DueAt.Equal(friday) || *d.Tasks[1].SegmentStart != 5 || d.Tasks[1].RecordingTitle != d.Title {
		t.Fatalf("tasks = %+v", d.Tasks)
	}
	if d.PendingPreset() != nil {
		t.Error("no reanalysis is pending")
	}

	// Повтор события ничего не дублирует.
	if err := e.p.AnalysisCompleted(e.ctx, msgID(events.AnalysisCompleted, rec, 1), ev); err != nil {
		t.Fatal(err)
	}
	if again, _ := e.r.Get(e.ctx, p, rec.ID); len(again.Tasks) != 2 {
		t.Errorf("duplicate event added tasks: %d", len(again.Tasks))
	}

	// Список: выжимка и счётчики; поиск по выжимке.
	q := "дача"
	page, err := e.r.List(e.ctx, p, usecase.ListInput{Query: &q})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("search by summary: %d, %v", len(page.Items), err)
	}
	if ex := page.Extras[rec.ID]; ex.SummaryPreview == nil || ex.Suggested != 2 || ex.Accepted != 0 {
		t.Errorf("extras = %+v", ex)
	}

	// Принять задачу, сдвинуть срок; календарь видит её по сроку.
	accepted := domain.TaskAccepted
	moved := friday.Add(2 * time.Hour)
	tk, err := e.a.PatchTask(e.ctx, p, d.Tasks[1].ID, domain.TaskPatch{Status: &accepted, DueAt: &moved})
	if err != nil || tk.Status != accepted || !tk.Edited || !tk.DueHasTime || tk.RecordingTitle != d.Title {
		t.Fatalf("patch = %+v, %v", tk, err)
	}
	from, to := friday.Add(-time.Hour), friday.Add(24*time.Hour)
	cal, err := e.a.ListTasks(e.ctx, p, usecase.TaskListInput{DueFrom: &from, DueTo: &to})
	if err != nil || len(cal.Items) != 1 || cal.Items[0].ID != tk.ID {
		t.Fatalf("calendar = %+v, %v", cal.Items, err)
	}
	status := "suggested"
	one := 1
	sug, err := e.a.ListTasks(e.ctx, p, usecase.TaskListInput{Status: &status, Limit: &one})
	if err != nil || len(sug.Items) != 1 || sug.NextCursor == nil {
		t.Fatalf("suggested page = %+v, %v", sug, err)
	}
	if next, _ := e.a.ListTasks(e.ctx, p, usecase.TaskListInput{Status: &status, Cursor: sug.NextCursor}); len(next.Items) != 0 {
		t.Errorf("second page = %d", len(next.Items))
	}

	ideas, err := e.a.ListIdeas(e.ctx, p, nil, nil)
	if err != nil || len(ideas.Items) != 1 || ideas.Items[0].RecordingTitle != d.Title {
		t.Fatalf("ideas = %+v, %v", ideas.Items, err)
	}

	// Экспорт: Markdown с задачами и сроком по поясу пользователя (Europe/Berlin: 10:00 UTC → 11:00).
	md, err := e.a.Export(e.ctx, p, rec.ID, domain.ExportAll, domain.ExportMarkdown)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# Покупки и звонок маме", "## Выжимка", "- [ ] Позвонить маме (срок: 11.12.2026 11:00)", "[0:05] В пятницу"} {
		if !strings.Contains(md, want) {
			t.Errorf("export lacks %q:\n%s", want, md)
		}
	}

	// Задачи и идеи записи из корзины не видны; чужой пользователь задачу не правит.
	other := e.principal(t, "Петя")
	if _, err := e.a.PatchTask(e.ctx, other, tk.ID, domain.TaskPatch{Status: &accepted}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("foreign task: %v", err)
	}
	if _, err := e.r.Trash(e.ctx, p, rec.ID); err != nil {
		t.Fatal(err)
	}
	if all, _ := e.a.ListTasks(e.ctx, p, usecase.TaskListInput{}); len(all.Items) != 0 {
		t.Errorf("trashed tasks listed: %d", len(all.Items))
	}
	if _, err := e.a.PatchTask(e.ctx, p, tk.ID, domain.TaskPatch{Status: &accepted}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("trashed task: %v", err)
	}

	// Окончательное удаление стирает разбор, задачи и идеи (GDPR).
	if err := e.r.Delete(e.ctx, p, rec.ID); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"analyses", "tasks", "ideas"} {
		var n int
		_ = e.pool.QueryRow(e.ctx, "SELECT count(*) FROM "+table).Scan(&n)
		if n != 0 {
			t.Errorf("%s left: %d", table, n)
		}
	}
	if e.exists(t, ev.AnalysisKey) {
		t.Error("analysis file survived deletion")
	}
}

func TestReanalysis(t *testing.T) {
	e := newAnalysisEnv(t)
	p := e.principal(t, "Маша")
	rec := e.transcribed(t, p, "Планёрка.m4a", 2)

	// Пока идёт первый разбор, переразбор недоступен.
	if _, err := e.a.Reanalyze(e.ctx, p, rec.ID, "fast"); !errors.Is(err, domain.ErrInvalidState) {
		t.Errorf("reanalyze while analyzing: %v", err)
	}
	ev := e.analyze(t, rec, 1, artifact(task("Купить хлеб", nil, 0), task("Позвонить маме", nil, 5), task("Отчёт", nil, 9)))
	if err := e.p.AnalysisCompleted(e.ctx, msgID(events.AnalysisCompleted, rec, 1), ev); err != nil {
		t.Fatal(err)
	}
	d, _ := e.r.Get(e.ctx, p, rec.ID)
	accepted, dismissed := domain.TaskAccepted, domain.TaskDismissed
	_, _ = e.a.PatchTask(e.ctx, p, d.Tasks[0].ID, domain.TaskPatch{Status: &accepted})
	_, _ = e.a.PatchTask(e.ctx, p, d.Tasks[1].ID, domain.TaskPatch{Status: &dismissed})

	// Пресет без обработчика и неизвестный пресет.
	if _, err := e.a.Reanalyze(e.ctx, p, rec.ID, "smart"); !errors.Is(err, domain.ErrModelUnavailable) {
		t.Errorf("smart without workers: %v", err)
	}
	if _, err := e.a.Reanalyze(e.ctx, p, rec.ID, "genius"); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("unknown preset: %v", err)
	}
	models, def := e.a.Models(e.ctx)
	if def != "fast" || len(models) != 2 || !models[0].Available || models[1].Available || models[1].Title != "Подробно" {
		t.Errorf("models = %+v, %s", models, def)
	}

	e.q[events.AnalysisQueue("smart")] = 1
	d, err := e.a.Reanalyze(e.ctx, p, rec.ID, "smart")
	if err != nil {
		t.Fatal(err)
	}
	if d.Status != domain.StatusAnalyzing || d.Version != 2 || d.Analysis == nil || d.PendingPreset() == nil || *d.PendingPreset() != "smart" {
		t.Fatalf("reanalyzing = %+v", d.Recording)
	}
	if req := e.lastAnalysisRequest(t, "smart"); req.Version != 2 || req.TranscriptKey != events.DerivedPrefix(rec.UserID, rec.ID, 1)+"transcript.json" {
		t.Errorf("smart request = %+v", req)
	}

	// Опоздавший результат первой версии отбрасывается, его файл удаляется; принятая расшифровка цела.
	late := e.analyze(t, rec, 1, artifact(task("Устаревшая задача", nil, 0)))
	late.AnalysisKey = events.DerivedPrefix(rec.UserID, rec.ID, 1) + "analysis-late.json"
	_ = e.writer.Put(e.ctx, late.AnalysisKey, []byte(`{}`), "application/json")
	if err := e.p.AnalysisCompleted(e.ctx, "late", late); err != nil {
		t.Fatal(err)
	}
	if e.exists(t, late.AnalysisKey) {
		t.Error("stale analysis file was not removed")
	}
	if !e.exists(t, events.DerivedPrefix(rec.UserID, rec.ID, 1)+"transcript.json") {
		t.Error("stale analysis cleanup removed the accepted transcript")
	}

	// Новый разбор: нетронутое предложение заменено, принятая и отклонённая задачи остались и не продублированы.
	smart := artifact(task("Купить хлеб", nil, 0), task("Позвонить маме", nil, 5), task("Записаться к врачу", nil, 20))
	smart.Title, smart.Model, smart.ModelPreset = "Планёрка: итоги", "fake-llm-30b", "smart"
	ev2 := e.analyze(t, rec, 2, smart)
	if err := e.p.AnalysisCompleted(e.ctx, msgID(events.AnalysisCompleted, rec, 2), ev2); err != nil {
		t.Fatal(err)
	}
	d, _ = e.r.Get(e.ctx, p, rec.ID)
	var texts []string
	for _, tk := range d.Tasks {
		texts = append(texts, string(tk.Status)+":"+tk.Text)
	}
	got := strings.Join(texts, "|")
	if d.Status != domain.StatusReady || d.Analysis.Model != "fake-llm-30b" || d.ModelPreset != "smart" ||
		got != "suggested:Записаться к врачу|accepted:Купить хлеб|dismissed:Позвонить маме" {
		t.Errorf("after reanalysis: %s, tasks %s", d.Status, got)
	}
}

func TestAnalysisFailureAndRetry(t *testing.T) {
	e := newAnalysisEnv(t)
	p := e.principal(t, "Маша")
	rec := e.transcribed(t, p, "Заметка.m4a", 3)

	fail := events.AnalysisFailure{RecordingID: rec.ID, UserID: rec.UserID, Version: 1, Code: events.CodeAnalysisFailed}
	if err := e.p.AnalysisFailed(e.ctx, msgID(events.AnalysisFailed, rec, 1), fail); err != nil {
		t.Fatal(err)
	}
	d, _ := e.r.Get(e.ctx, p, rec.ID)
	if d.Status != domain.StatusError || *d.ErrorCode != domain.ErrorAnalysisFailed || d.Transcript == nil {
		t.Fatalf("failed = %+v", d.Recording)
	}
	if _, err := e.a.Export(e.ctx, p, rec.ID, domain.ExportSummary, domain.ExportText); !errors.Is(err, domain.ErrNotReady) {
		t.Errorf("export without analysis: %v", err)
	}
	if txt, err := e.a.Export(e.ctx, p, rec.ID, domain.ExportTranscript, domain.ExportText); err != nil || !strings.Contains(txt, "[0:00] Завтра купить хлеб") {
		t.Errorf("transcript export: %q, %v", txt, err)
	}

	// Повтор с готовой расшифровкой идёт сразу в разбор, без нового распознавания.
	d, err := e.r.Retry(e.ctx, p, rec.ID)
	if err != nil || d.Status != domain.StatusAnalyzing || d.Version != 2 {
		t.Fatalf("retry = %+v, %v", d.Recording, err)
	}
	if req := e.lastAnalysisRequest(t, "fast"); req.Version != 2 {
		t.Errorf("retry request version = %d", req.Version)
	}

	// Битый файл разбора — ошибка internal, а не вечное ожидание.
	ev := e.analyze(t, rec, 2, artifact())
	_ = e.writer.Put(e.ctx, ev.AnalysisKey, []byte("не json"), "application/json")
	if err := e.p.AnalysisCompleted(e.ctx, msgID(events.AnalysisCompleted, rec, 2), ev); err != nil {
		t.Fatal(err)
	}
	if d, _ := e.r.Get(e.ctx, p, rec.ID); d.Status != domain.StatusError || *d.ErrorCode != domain.ErrorInternal {
		t.Errorf("broken artifact = %+v", d.Recording)
	}

	// Зависший разбор становится analysis_failed по своему таймауту.
	stuck := e.transcribed(t, p, "Долгая.m4a", 4)
	time.Sleep(20 * time.Millisecond)
	if n, err := e.p.FailStalled(e.ctx, time.Hour, 10*time.Millisecond); err != nil || n != 1 {
		t.Fatalf("stalled analyses = %d, %v", n, err)
	}
	if d, _ := e.r.Get(e.ctx, p, stuck.ID); d.Status != domain.StatusError || *d.ErrorCode != domain.ErrorAnalysisFailed || d.Version != 2 {
		t.Errorf("stalled analysis = %+v", d.Recording)
	}
}
