package domain_test

import (
	"errors"
	"math"
	"testing"

	"github.com/St1cky1/tiho-recorder/backend/internal/api/domain"
)

func queued() domain.Recording {
	return domain.Recording{Status: domain.StatusQueued, Version: 2}
}

func TestTranscriptionProgress(t *testing.T) {
	r := queued()
	if err := r.TranscriptionProgress(2, 0); err != nil || r.Status != domain.StatusTranscribing || *r.Progress != 0 {
		t.Fatalf("start: %v %+v", err, r)
	}
	_ = r.TranscriptionProgress(2, 0.6)
	_ = r.TranscriptionProgress(2, 0.4) // пришло позже, отправлено раньше
	if *r.Progress != 0.6 {
		t.Errorf("progress went back: %v", *r.Progress)
	}
	_ = r.TranscriptionProgress(2, math.NaN())
	_ = r.TranscriptionProgress(2, 7)
	if *r.Progress != 1 {
		t.Errorf("progress = %v", *r.Progress)
	}
	if err := r.TranscriptionProgress(1, 0.9); !errors.Is(err, domain.ErrStale) {
		t.Errorf("old version: %v", err)
	}
	c := queued()
	_ = c.Cancel()
	if err := c.TranscriptionProgress(c.Version, 0.5); !errors.Is(err, domain.ErrStale) {
		t.Errorf("canceled: %v", err)
	}
}

func transcription(text string) domain.Transcription {
	return domain.Transcription{
		Language: "ru", Model: "m", DurationSeconds: 12.5, Peaks: []float32{0.2, 1},
		Segments: []domain.Segment{{Start: 0, End: 2, Text: text}}, PlaybackKey: "k/playback.m4a", PlaybackBytes: 100,
	}
}

func TestCompleteTranscription(t *testing.T) {
	r := queued()
	_ = r.TranscriptionProgress(2, 0.5)
	if err := r.CompleteTranscription(2, transcription(" Купить хлеб ")); err != nil {
		t.Fatal(err)
	}
	if r.Status != domain.StatusReady || r.Progress != nil || *r.DurationSeconds != 12.5 || *r.PlaybackKey != "k/playback.m4a" || len(r.Peaks) != 2 {
		t.Errorf("ready = %+v", r)
	}
	if err := r.CompleteTranscription(2, transcription("ещё раз")); !errors.Is(err, domain.ErrStale) {
		t.Errorf("second completion: %v", err)
	}
	if err := r.TranscriptionProgress(2, 0.9); !errors.Is(err, domain.ErrStale) || r.Status != domain.StatusReady {
		t.Errorf("late progress must not reopen: %v %s", err, r.Status)
	}

	silent := queued()
	if err := silent.CompleteTranscription(2, transcription("  ")); err != nil {
		t.Fatal(err)
	}
	if silent.Status != domain.StatusError || *silent.ErrorCode != domain.ErrorNoSpeech || silent.PlaybackKey == nil {
		t.Errorf("no speech = %+v (playback must stay)", silent)
	}
	if err := silent.Retry(); err != nil || silent.Status != domain.StatusQueued || silent.ErrorCode != nil {
		t.Errorf("retry after no speech: %v %+v", err, silent)
	}
}

func TestFailAndStall(t *testing.T) {
	r := queued()
	if err := r.FailTranscription(2, domain.ErrorAudioTooLong); err != nil || r.Status != domain.StatusError ||
		*r.ErrorCode != domain.ErrorAudioTooLong || *r.ErrorMessage == "" {
		t.Errorf("fail: %v %+v", err, r)
	}
	u := queued()
	_ = u.FailTranscription(2, "segfault")
	if *u.ErrorCode != domain.ErrorInternal {
		t.Errorf("unknown code = %s", *u.ErrorCode)
	}

	s := queued()
	if err := s.Stall(); !errors.Is(err, domain.ErrInvalidState) {
		t.Errorf("stall queued: %v", err) // в очереди можно ждать сколько угодно
	}
	_ = s.TranscriptionProgress(2, 0.1)
	if err := s.Stall(); err != nil || s.Status != domain.StatusError || s.Version != 3 || *s.ErrorCode != domain.ErrorInternal {
		t.Errorf("stall: %v %+v", err, s)
	}
}

func TestTranscriptText(t *testing.T) {
	got := domain.TranscriptText([]domain.Segment{{Text: " Привет."}, {Text: ""}, {Text: "Как дела? "}})
	if got != "Привет. Как дела?" {
		t.Errorf("text = %q", got)
	}
}
