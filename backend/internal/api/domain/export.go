package domain

import (
	"fmt"
	"strings"
	"time"
)

// ExportSection — что выгрузить.
type ExportSection string

// Разделы экспорта из контракта.
const (
	ExportSummary    ExportSection = "summary"
	ExportTranscript ExportSection = "transcript"
	ExportIdeas      ExportSection = "ideas"
	ExportTasks      ExportSection = "tasks"
	ExportAll        ExportSection = "all"
)

// ExportFormat — Markdown или простой текст.
type ExportFormat string

// Форматы экспорта из контракта.
const (
	ExportMarkdown ExportFormat = "md"
	ExportText     ExportFormat = "txt"
)

// Export собирает текст записи для «Поделиться». Сроки — по часовому поясу пользователя tz.
// Без нужных данных (разбора для выжимки, задач и идей; расшифровки для неё самой) — ErrNotReady.
func Export(d RecordingDetail, section ExportSection, format ExportFormat, tz string) (string, error) {
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	needAnalysis := section != ExportTranscript
	if (needAnalysis && d.Analysis == nil) || (section == ExportTranscript && d.Transcript == nil) {
		return "", ErrNotReady
	}
	w := &exportWriter{md: format == ExportMarkdown}
	w.title(1, d.Title)
	when := d.CreatedAt
	if d.RecordedAt != nil {
		when = *d.RecordedAt
	}
	w.line(w.em(when.In(loc).Format("02.01.2006 15:04")))

	if section == ExportSummary || section == ExportAll {
		a := d.Analysis
		w.title(2, "Выжимка")
		w.line(a.Summary)
		w.list("Главное", a.KeyPoints)
		w.list("Неясно", a.Uncertainties)
	}
	if section == ExportTasks || section == ExportAll {
		w.title(2, "Задачи")
		n := 0
		for _, t := range d.Tasks {
			if t.Status == TaskDismissed {
				continue
			}
			n++
			w.task(t, loc)
		}
		if n == 0 {
			w.line("Задач нет.")
		}
	}
	if section == ExportIdeas || section == ExportAll {
		w.title(2, "Идеи")
		if len(d.Analysis.Ideas) == 0 {
			w.line("Идей нет.")
		}
		for _, idea := range d.Analysis.Ideas {
			w.bullet(idea)
		}
	}
	if (section == ExportTranscript || section == ExportAll) && d.Transcript != nil {
		w.title(2, "Расшифровка")
		for _, s := range d.Transcript.Segments {
			w.line(fmt.Sprintf("[%s] %s", Timestamp(s.Start), strings.TrimSpace(s.Text)))
		}
	}
	return strings.TrimRight(w.b.String(), "\n") + "\n", nil
}

// Timestamp — момент записи как «0:41» или «1:02:03».
func Timestamp(seconds float64) string {
	s := int(max(seconds, 0))
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

type exportWriter struct {
	b  strings.Builder
	md bool
}

func (w *exportWriter) title(level int, text string) {
	if w.b.Len() > 0 {
		w.b.WriteString("\n")
	}
	if w.md {
		w.b.WriteString(strings.Repeat("#", level) + " ")
	}
	w.b.WriteString(text + "\n")
}

func (w *exportWriter) line(text string) { w.b.WriteString(text + "\n") }

func (w *exportWriter) em(text string) string {
	if w.md {
		return "_" + text + "_"
	}
	return text
}

func (w *exportWriter) bullet(text string) {
	if w.md {
		w.b.WriteString("- " + text + "\n")
		return
	}
	w.b.WriteString("• " + text + "\n")
}

func (w *exportWriter) list(title string, items []string) {
	if len(items) == 0 {
		return
	}
	w.title(3, title)
	for _, it := range items {
		w.bullet(it)
	}
}

func (w *exportWriter) task(t Task, loc *time.Location) {
	text := t.Text
	if t.DueAt != nil {
		layout := "02.01.2006"
		if t.DueHasTime {
			layout += " 15:04"
		}
		text += " (срок: " + t.DueAt.In(loc).Format(layout) + ")"
	} else if t.DueHint != "" {
		text += " (срок: " + t.DueHint + ")"
	}
	mark := map[bool]string{true: "[x] ", false: "[ ] "}[t.Status == TaskDone]
	if w.md {
		w.b.WriteString("- " + mark + text + "\n")
		return
	}
	w.b.WriteString(mark + text + "\n")
}
