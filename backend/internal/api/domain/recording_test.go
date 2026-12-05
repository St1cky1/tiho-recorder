package domain

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestRecordingTransitions(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		name    string
		from    RecordingStatus
		trashed bool
		act     func(*Recording) error
		want    RecordingStatus
		version int
		err     error
	}{
		{"cancel queued", StatusQueued, false, (*Recording).Cancel, StatusCanceled, 2, nil},
		{"cancel analyzing", StatusAnalyzing, false, (*Recording).Cancel, StatusCanceled, 2, nil},
		{"cancel ready", StatusReady, false, (*Recording).Cancel, StatusReady, 1, ErrInvalidState},
		{"retry error", StatusError, false, retry(false), StatusQueued, 2, nil},
		{"retry canceled", StatusCanceled, false, retry(false), StatusQueued, 2, nil},
		{"retry with transcript analyzes", StatusError, false, retry(true), StatusAnalyzing, 2, nil},
		{"retry ready", StatusReady, false, retry(false), StatusReady, 1, ErrInvalidState},
		{"retry in trash", StatusError, true, retry(true), StatusError, 1, ErrInvalidState},
		{"reanalyze ready", StatusReady, false, reanalyze, StatusAnalyzing, 2, nil},
		{"reanalyze error", StatusError, false, reanalyze, StatusAnalyzing, 2, nil},
		{"reanalyze active", StatusAnalyzing, false, reanalyze, StatusAnalyzing, 1, ErrInvalidState},
		{"reanalyze in trash", StatusReady, true, reanalyze, StatusReady, 1, ErrInvalidState},
		{"trash active cancels", StatusTranscribing, false, func(r *Recording) error { return r.Trash(now) }, StatusCanceled, 2, nil},
		{"trash ready keeps status", StatusReady, false, func(r *Recording) error { return r.Trash(now) }, StatusReady, 1, nil},
		{"trash twice", StatusReady, true, func(r *Recording) error { return r.Trash(now) }, StatusReady, 1, ErrInvalidState},
		{"restore", StatusCanceled, true, (*Recording).Restore, StatusCanceled, 1, nil},
		{"restore not trashed", StatusReady, false, (*Recording).Restore, StatusReady, 1, ErrInvalidState},
	} {
		r := &Recording{Status: tc.from, Version: 1}
		if tc.trashed {
			r.DeletedAt = &now
		}
		err := tc.act(r)
		if !errors.Is(err, tc.err) || r.Status != tc.want || r.Version != tc.version {
			t.Errorf("%s: status %s, version %d, err %v", tc.name, r.Status, r.Version, err)
		}
	}
	code := "no_speech"
	r := &Recording{Status: StatusError, Version: 1, ErrorCode: &code}
	if err := r.Retry(false); err != nil || r.ErrorCode != nil {
		t.Errorf("retry keeps error: %v", r.ErrorCode)
	}
	if err := (&Recording{}).CheckPurge(); !errors.Is(err, ErrNotInTrash) {
		t.Errorf("purge outside trash: %v", err)
	}
}

func retry(hasTranscript bool) func(*Recording) error {
	return func(r *Recording) error { return r.Retry(hasTranscript) }
}

func reanalyze(r *Recording) error { return r.Reanalyze("smart") }

func TestRecordingApply(t *testing.T) {
	r := &Recording{Title: "a"}
	if err := r.Apply(RecordingPatch{}); !errors.Is(err, ErrValidation) {
		t.Errorf("empty patch: %v", err)
	}
	long := strings.Repeat("я", 181)
	if err := r.Apply(RecordingPatch{Title: &long}); !errors.Is(err, ErrValidation) {
		t.Errorf("long title: %v", err)
	}
	blank := "   "
	if err := r.Apply(RecordingPatch{Title: &blank}); !errors.Is(err, ErrValidation) {
		t.Errorf("blank title: %v", err)
	}
	cat := "Встречи"
	if err := r.Apply(RecordingPatch{Category: &cat}); err != nil || !r.CategoryManual || r.TitleManual {
		t.Errorf("category: %+v, %v", r, err)
	}
}

func TestTitleFromFilename(t *testing.T) {
	for in, want := range map[string]string{
		"Планёрка.m4a":   "Планёрка",
		"  note .mp3  ":  "note",
		".hidden":        ".hidden",
		"без расширения": "без расширения",
		".m4a ":          ".m4a",
		" . ":            "Запись",
	} {
		if got := TitleFromFilename(in); got != want {
			t.Errorf("TitleFromFilename(%q) = %q, want %q", in, got, want)
		}
	}
	if got := TitleFromFilename(strings.Repeat("я", 300) + ".m4a"); len([]rune(got)) != 180 {
		t.Errorf("long name -> %d runes", len([]rune(got)))
	}
}

func TestParseUpload(t *testing.T) {
	limits := UploadLimits{MaxBytes: 100, MaxDurationSeconds: 60}
	presets := []string{"fast", "smart"}
	spec, err := ParseUpload(UploadRequest{Filename: `C:\Users\a\Голос\запись 1.m4a`, ContentType: "audio/mp4; codecs=mp4a", Bytes: 100}, limits, presets)
	if err != nil || spec.Filename != "запись 1.m4a" || spec.ContentType != "audio/mp4" || spec.Source != SourceImport || spec.ModelPreset != nil {
		t.Fatalf("spec = %+v, %v", spec, err)
	}
	ctl := "a\x00b\n.m4a"
	if spec, err := ParseUpload(UploadRequest{Filename: ctl, ContentType: "audio/ogg", Bytes: 1}, limits, presets); err != nil || spec.Filename != "ab.m4a" {
		t.Errorf("control chars: %q, %v", spec.Filename, err)
	}
	if _, err := ParseUpload(UploadRequest{Filename: "a", ContentType: "audio/mp4", Bytes: 0}, limits, presets); !errors.Is(err, ErrValidation) {
		t.Errorf("zero bytes: %v", err)
	}
	upper := strings.Repeat("A", 64)
	if _, err := ParseUpload(UploadRequest{Filename: "a", ContentType: "audio/mp4", Bytes: 1, SHA256: &upper}, limits, presets); !errors.Is(err, ErrValidation) {
		t.Errorf("uppercase sha: %v", err)
	}
	src := "web"
	if _, err := ParseUpload(UploadRequest{Filename: "a", ContentType: "audio/mp4", Bytes: 1, Source: &src}, limits, presets); !errors.Is(err, ErrValidation) {
		t.Errorf("bad source: %v", err)
	}
	if _, err := ParseUpload(UploadRequest{Filename: "a", ContentType: "video/mp4", Bytes: 1}, limits, presets); !errors.Is(err, ErrUnsupportedMedia) {
		t.Errorf("video: %v", err)
	}
}

func TestPartSize(t *testing.T) {
	for bytes, want := range map[int64]int64{
		1:                      MinPartSize,
		100 << 20:              MinPartSize,
		MinPartSize * 10_000:   MinPartSize,
		MinPartSize*10_000 + 1: MinPartSize + 1,
	} {
		if got := PartSizeFor(bytes); got != want {
			t.Errorf("PartSizeFor(%d) = %d, want %d", bytes, got, want)
		}
		u := Upload{Bytes: bytes, PartSize: PartSizeFor(bytes)}
		if u.Parts() > MaxParts || int64(u.Parts())*u.PartSize < bytes {
			t.Errorf("%d bytes: %d parts of %d", bytes, u.Parts(), u.PartSize)
		}
	}
}
