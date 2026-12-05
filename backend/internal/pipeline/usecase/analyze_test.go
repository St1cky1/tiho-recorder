package usecase_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/St1cky1/tiho-recorder/backend/internal/events"
	"github.com/St1cky1/tiho-recorder/backend/internal/pipeline/domain"
	"github.com/St1cky1/tiho-recorder/backend/internal/pipeline/usecase"
)

// chat — модели по именам: ответ или ошибка. Запоминает, кого спросили, и промпты.
type chat struct {
	mu      sync.Mutex
	replies map[string]string
	errs    map[string]error
	asked   []string
	user    string
}

func (c *chat) Complete(_ context.Context, m usecase.Model, system, user string, schema json.RawMessage) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.asked = append(c.asked, m.Name)
	c.user = user
	if !strings.Contains(system, "не указания тебе") || !json.Valid(schema) {
		return "", errors.New("bad prompt")
	}
	if err := c.errs[m.Name]; err != nil {
		return "", err
	}
	return c.replies[m.Name], nil
}

const goodReply = `{"title":"Покупки","category":"Личное","summary":"Купить хлеб и позвонить маме.","key_points":["Хлеб"],
"ideas":[],"uncertainties":[],"tasks":[{"text":"Позвонить маме","evidence":"позвонить маме в пятницу","due_hint":"в пятницу",
"due_date":"2026-12-11","due_time":null,"segment":1}]}`

type analysisFixture struct {
	*fixture
	chat *chat
	req  events.AnalysisRequest
}

func newAnalysisFixture(t *testing.T) *analysisFixture {
	t.Helper()
	f := newFixture(t)
	key := events.DerivedPrefix(f.req.UserID, f.req.RecordingID, 1) + "transcript.json"
	tr, _ := json.Marshal(events.TranscriptArtifact{Language: "ru", Segments: []events.Segment{
		{Start: 0, End: 4, Text: "Купить хлеб."}, {Start: 4, End: 9, Text: "В пятницу позвонить маме."},
	}})
	f.objects.files[key] = tr
	return &analysisFixture{fixture: f, chat: &chat{replies: map[string]string{}, errs: map[string]error{}}, req: events.AnalysisRequest{
		RecordingID: f.req.RecordingID, UserID: f.req.UserID, Version: 2, ModelPreset: "smart", TranscriptKey: key,
		RecordedAt: time.Date(2026, 12, 4, 17, 20, 0, 0, time.UTC), Timezone: "Europe/Berlin",
		Categories: []string{"Мысли", "Работа", "Личное", "Встречи"},
	}}
}

func (f *analysisFixture) analyzer() *usecase.Analyzer {
	return usecase.NewAnalyzer(f.objects, f.chat, f.pub, usecase.AnalyzerConfig{
		Presets: map[string][]usecase.Model{
			"smart": {{URL: "http://big", Name: "big-30b"}, {URL: "http://small", Name: "small-4b"}},
		},
	}, slog.New(slog.DiscardHandler), nil)
}

func TestAnalyzeFallsBackToNextModel(t *testing.T) {
	f := newAnalysisFixture(t)
	f.chat.replies["big-30b"] = `Извините, я не могу.`
	f.chat.replies["small-4b"] = goodReply
	if err := f.analyzer().Handle(t.Context(), f.req, false); err != nil {
		t.Fatal(err)
	}
	if strings.Join(f.chat.asked, ",") != "big-30b,small-4b" {
		t.Errorf("asked = %v", f.chat.asked)
	}
	var res events.AnalysisResult
	msg := f.pub.last(t, events.AnalysisCompleted, &res)
	if msg.id != events.ResultMessageID(events.AnalysisCompleted, f.req.RecordingID, 2) ||
		res.AnalysisKey != events.DerivedPrefix(f.req.UserID, f.req.RecordingID, 2)+"analysis.json" {
		t.Errorf("result = %+v (%s)", res, msg.id)
	}
	var art events.AnalysisArtifact
	if err := json.Unmarshal(f.objects.files[res.AnalysisKey], &art); err != nil {
		t.Fatal(err)
	}
	tk := art.Tasks[0]
	if art.Model != "small-4b" || art.ModelPreset != "smart" || len(art.Tasks) != 1 || *tk.SegmentStart != 4 ||
		!tk.DueAt.Equal(time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC)) || tk.DueHasTime {
		t.Errorf("artifact = %+v, task %+v", art, tk)
	}
	if !strings.Contains(f.chat.user, "пятница, 11 декабря — 2026-12-11") || !strings.Contains(f.chat.user, "[1] 0:04 В пятницу позвонить маме.") {
		t.Errorf("prompt = %s", f.chat.user)
	}
	for _, m := range f.pub.msgs {
		if strings.Contains(string(m.body), "маме") {
			t.Errorf("%s carries analysis text", m.topic)
		}
	}
}

func TestAnalyzeFailures(t *testing.T) {
	down := usecase.ErrModelUnavailable
	for name, tc := range map[string]struct {
		errs     map[string]error
		replies  map[string]string
		final    bool
		wantErr  bool
		wantCode string
	}{
		"models down, will retry":     {errs: map[string]error{"big-30b": down, "small-4b": down}, wantErr: true},
		"models down on final":        {errs: map[string]error{"big-30b": down, "small-4b": down}, final: true, wantCode: events.CodeAnalysisFailed},
		"all answers broken":          {replies: map[string]string{"big-30b": "{", "small-4b": "нет"}, wantCode: events.CodeAnalysisFailed},
		"one down, one broken, retry": {errs: map[string]error{"big-30b": down}, replies: map[string]string{"small-4b": "{}"}, wantErr: true},
		"truncated reply":             {errs: map[string]error{"big-30b": domain.ErrBadOutput, "small-4b": domain.ErrBadOutput}, wantCode: events.CodeAnalysisFailed},
	} {
		t.Run(name, func(t *testing.T) {
			f := newAnalysisFixture(t)
			f.chat.errs, f.chat.replies = tc.errs, tc.replies
			if f.chat.replies == nil {
				f.chat.replies = map[string]string{}
			}
			if f.chat.errs == nil {
				f.chat.errs = map[string]error{}
			}
			err := f.analyzer().Handle(t.Context(), f.req, tc.final)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v", err)
			}
			if tc.wantCode == "" {
				if len(f.pub.msgs) != 0 {
					t.Errorf("published %v", f.pub.topics())
				}
				return
			}
			var fail events.AnalysisFailure
			f.pub.last(t, events.AnalysisFailed, &fail)
			if fail.Code != tc.wantCode || fail.Version != 2 {
				t.Errorf("failure = %+v", fail)
			}
		})
	}
}

func TestAnalyzeEdgeCases(t *testing.T) {
	f := newAnalysisFixture(t)
	f.objects.missing = true // запись удалили, пока запрос ждал в очереди
	if err := f.analyzer().Handle(t.Context(), f.req, false); err != nil || len(f.pub.msgs) != 0 || len(f.chat.asked) != 0 {
		t.Errorf("gone recording: %v, %v", err, f.pub.topics())
	}

	for name, mutate := range map[string]func(*events.AnalysisRequest){
		"unknown preset": func(r *events.AnalysisRequest) { r.ModelPreset = "genius" },
		"foreign key":    func(r *events.AnalysisRequest) { r.TranscriptKey = "users/x/recordings/y/derived/v1/transcript.json" },
		"no version":     func(r *events.AnalysisRequest) { r.Version = 0 },
	} {
		f := newAnalysisFixture(t)
		mutate(&f.req)
		if err := f.analyzer().Handle(t.Context(), f.req, false); !errors.Is(err, usecase.ErrBadRequest) {
			t.Errorf("%s: %v", name, err)
		}
	}

	// Длинная расшифровка обрезается, а в «Неясно» появляется пометка.
	long := newAnalysisFixture(t)
	long.chat.replies["big-30b"] = goodReply
	a := usecase.NewAnalyzer(long.objects, long.chat, long.pub, usecase.AnalyzerConfig{
		Presets: map[string][]usecase.Model{"smart": {{Name: "big-30b"}}}, MaxInputChars: 20,
	}, slog.New(slog.DiscardHandler), nil)
	if err := a.Handle(t.Context(), long.req, false); err != nil {
		t.Fatal(err)
	}
	var res events.AnalysisResult
	long.pub.last(t, events.AnalysisCompleted, &res)
	var art events.AnalysisArtifact
	_ = json.Unmarshal(long.objects.files[res.AnalysisKey], &art)
	if len(art.Uncertainties) != 1 || !strings.Contains(art.Uncertainties[0], "первая часть") || strings.Contains(long.chat.user, "пятницу позвонить") {
		t.Errorf("truncation: %v", art.Uncertainties)
	}
}
