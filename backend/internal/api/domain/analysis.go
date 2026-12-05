package domain

import (
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// ErrModelUnavailable — у пресета сейчас нет обработчика: переразбор не запускается, чтобы не ждать вслепую.
var ErrModelUnavailable = errors.New("model preset has no running worker")

// ErrNotReady — для действия нужен готовый разбор или расшифровка.
var ErrNotReady = errors.New("recording has no analysis yet")

// Analysis — сохранённый разбор записи.
type Analysis struct {
	RecordingID   uuid.UUID
	Title         string
	Category      string
	Summary       string
	KeyPoints     []string
	Ideas         []string
	Uncertainties []string
	Model         string
	ModelPreset   string
	CreatedAt     time.Time
}

// TaskStatus — состояние задачи из разбора.
type TaskStatus string

// Статусы задачи из контракта.
const (
	TaskSuggested TaskStatus = "suggested"
	TaskAccepted  TaskStatus = "accepted"
	TaskDismissed TaskStatus = "dismissed"
	TaskDone      TaskStatus = "done"
)

// ParseTaskStatus проверяет статус из запроса.
func ParseTaskStatus(s string) (TaskStatus, error) {
	switch st := TaskStatus(s); st {
	case TaskSuggested, TaskAccepted, TaskDismissed, TaskDone:
		return st, nil
	}
	return "", invalid("status", "unknown task status")
}

// Task — задача, которую разбор нашёл в записи. Принятая задача со сроком — подтверждённое напоминание.
type Task struct {
	ID             uuid.UUID
	RecordingID    uuid.UUID
	UserID         uuid.UUID
	RecordingTitle string
	Text           string
	Evidence       string
	DueHint        string
	DueAt          *time.Time
	DueHasTime     bool
	SegmentStart   *float32
	Status         TaskStatus
	Edited         bool
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// TaskPatch — правка задачи пользователем; nil — не менять. ClearDue убирает срок.
type TaskPatch struct {
	Status     *TaskStatus
	Text       *string
	DueHint    *string
	DueAt      *time.Time
	ClearDue   bool
	DueHasTime *bool
}

// Apply проверяет и применяет правку. Правка текста или срока помечает задачу edited: новый разбор её не заменит.
func (t *Task) Apply(p TaskPatch) error {
	if p.Status == nil && p.Text == nil && p.DueHint == nil && p.DueAt == nil && !p.ClearDue && p.DueHasTime == nil {
		return invalid("body", "at least one field is required")
	}
	if p.DueAt != nil && p.ClearDue {
		return invalid("due_at", "conflicting values")
	}
	if p.Text != nil {
		text := strings.TrimSpace(*p.Text)
		if n := utf8.RuneCountInString(text); n < 1 || n > 4000 {
			return invalid("text", "must be 1 to 4000 characters")
		}
		if text != t.Text {
			t.Text, t.Edited = text, true
		}
	}
	if p.DueHint != nil {
		hint := strings.TrimSpace(*p.DueHint)
		if utf8.RuneCountInString(hint) > 4000 {
			return invalid("due_hint", "must be at most 4000 characters")
		}
		if hint != t.DueHint {
			t.DueHint, t.Edited = hint, true
		}
	}
	switch {
	case p.ClearDue:
		if p.DueHasTime != nil {
			return invalid("due_has_time", "requires due_at")
		}
		if t.DueAt != nil {
			t.DueAt, t.DueHasTime, t.Edited = nil, false, true
		}
	case p.DueAt != nil:
		at := p.DueAt.UTC()
		t.DueAt, t.DueHasTime, t.Edited = &at, p.DueHasTime == nil || *p.DueHasTime, true
	case p.DueHasTime != nil:
		if t.DueAt == nil {
			return invalid("due_has_time", "requires due_at")
		}
		if *p.DueHasTime != t.DueHasTime {
			t.DueHasTime, t.Edited = *p.DueHasTime, true
		}
	}
	if p.Status != nil {
		t.Status = *p.Status
	}
	return nil
}

// MergeTasks решает, что сделать с задачами записи после нового разбора: заменить нетронутые предложения
// (suggested, без правок) новыми. Принятые, выполненные, отклонённые и отредактированные остаются, и новое
// предложение с тем же текстом, что у оставшейся задачи, не добавляется: отклонённое не вернётся.
func MergeTasks(existing, proposed []Task) (drop []uuid.UUID, add []Task) {
	kept := map[string]bool{}
	for _, t := range existing {
		if t.Status == TaskSuggested && !t.Edited {
			drop = append(drop, t.ID)
			continue
		}
		kept[normalizeTask(t.Text)] = true
	}
	for _, t := range proposed {
		key := normalizeTask(t.Text)
		if key == "" || kept[key] {
			continue
		}
		kept[key] = true
		add = append(add, t)
	}
	return drop, add
}

func normalizeTask(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.Trim(strings.TrimSpace(s), ".!"))), " ")
}

// Idea — идея из разбора, для общей ленты идей.
type Idea struct {
	ID             uuid.UUID
	RecordingID    uuid.UUID
	RecordingTitle string
	Text           string
	CreatedAt      time.Time
}

// ModelPreset — пресет модели разбора, как его видит клиент.
type ModelPreset struct {
	ID          string
	Title       string
	Description string
	Available   bool
}

// presetTitles — подписи известных пресетов. Неизвестный пресет показывается по id.
var presetTitles = map[string][2]string{
	"fast":  {"Быстро", "Быстрее, для коротких заметок"},
	"smart": {"Подробно", "Медленнее, лучше на длинных встречах"},
}

// PresetInfo — пресет с подписью для человека.
func PresetInfo(id string, available bool) ModelPreset {
	p := ModelPreset{ID: id, Title: id, Available: available}
	if t, ok := presetTitles[id]; ok {
		p.Title, p.Description = t[0], t[1]
	}
	return p
}

// CompleteAnalysis принимает разбор: запись готова. Название и категория из разбора заменяют только
// не заданные пользователем; категория вне списка не принимается.
func (r *Recording) CompleteAnalysis(version int, a Analysis) error {
	if version != r.Version || r.Status != StatusAnalyzing {
		return ErrStale
	}
	if t := strings.TrimSpace(a.Title); !r.TitleManual && t != "" {
		if utf8.RuneCountInString(t) > 180 {
			t = string([]rune(t)[:180])
		}
		r.Title = t
	}
	if !r.CategoryManual && slices.Contains(Categories, a.Category) {
		r.Category = a.Category
	}
	r.ModelPreset = a.ModelPreset
	r.Status, r.Progress = StatusReady, nil
	r.ErrorCode, r.ErrorMessage = nil, nil
	return nil
}

// FailAnalysis — разобрать не удалось. Расшифровка остаётся, повтор идёт сразу в разбор.
func (r *Recording) FailAnalysis(version int, code string) error {
	if version != r.Version || r.Status != StatusAnalyzing {
		return ErrStale
	}
	if code != ErrorInternal {
		code = ErrorAnalysisFailed
	}
	r.fail(code)
	return nil
}

// Reanalyze — разобрать готовую расшифровку заново пресетом preset. Прежний разбор виден, пока не готов новый.
func (r *Recording) Reanalyze(preset string) error {
	if r.InTrash() || r.Status.Active() {
		return ErrInvalidState
	}
	r.ModelPreset = preset
	r.startAnalysis()
	return nil
}

func (r *Recording) startAnalysis() {
	r.Status = StatusAnalyzing
	r.Version++
	r.Progress = nil
	r.ErrorCode, r.ErrorMessage = nil, nil
}
