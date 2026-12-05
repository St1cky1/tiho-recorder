package stt_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/St1cky1/tiho-recorder/backend/internal/pipeline/adapter/stt"
	"github.com/St1cky1/tiho-recorder/backend/internal/pipeline/adapter/stt/stttest"
	"github.com/St1cky1/tiho-recorder/backend/internal/pipeline/domain"
)

// pcm — вымышленное аудио: seconds секунд PCM s16le 16 кГц.
func pcm(t *testing.T, seconds float64) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "audio.pcm")
	data := make([]byte, int(seconds*16000)*2)
	for i := range data {
		data[i] = byte(i * 7)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTranscribeStreamsAudioAndCollectsSegments(t *testing.T) {
	fake, addr := stttest.Start(t,
		stttest.Segment{From: 0, To: 0.5, Text: "Купить хлеб"},
		stttest.Segment{From: 0.5, To: 1, Text: "и позвонить маме"},
	)
	c, err := stt.New(addr, "ru")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })

	var progress []float64
	tr, err := c.Transcribe(t.Context(), pcm(t, 10), "rec-1", func(p float64) { progress = append(progress, p) })
	if err != nil {
		t.Fatal(err)
	}
	if len(tr.Segments) != 2 || tr.Segments[1].Text != "и позвонить маме" || tr.Segments[1].End != 10 {
		t.Errorf("segments = %+v", tr.Segments)
	}
	if tr.Language != "ru" || tr.Model != "fake-stt" {
		t.Errorf("transcript = %+v", tr)
	}
	if len(progress) == 0 || progress[len(progress)-1] != 1 {
		t.Errorf("progress = %v", progress)
	}
	reqs := fake.Requests()
	// 10 с по 32 000 байт: несколько сообщений по 64 КиБ дошли целиком.
	if len(reqs) != 1 || reqs[0].Bytes != 320000 || reqs[0].Config.GetJobId() != "rec-1" || reqs[0].Config.GetLanguage() != "ru" {
		t.Errorf("requests = %+v", reqs)
	}
}

func TestTranscribeMapsStatusCodes(t *testing.T) {
	fake, addr := stttest.Start(t)
	c, err := stt.New(addr, "ru")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	path := pcm(t, 1)
	for code, want := range map[codes.Code]error{
		codes.InvalidArgument:   domain.ErrAudioUnreadable,
		codes.ResourceExhausted: domain.ErrAudioTooLong,
	} {
		fake.FailWith(code)
		if _, err := c.Transcribe(t.Context(), path, "rec", func(float64) {}); !errors.Is(err, want) {
			t.Errorf("%s: err = %v, want %v", code, err, want)
		}
	}
	fake.FailWith(codes.Unavailable)
	_, err = c.Transcribe(t.Context(), path, "rec", func(float64) {})
	if err == nil || errors.Is(err, domain.ErrAudioUnreadable) || errors.Is(err, domain.ErrAudioTooLong) {
		t.Errorf("unavailable must be retryable, got %v", err)
	}
}

func TestTranscribeServiceDown(t *testing.T) {
	c, err := stt.New("127.0.0.1:1", "ru")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	_, err = c.Transcribe(t.Context(), pcm(t, 1), "rec", func(float64) {})
	if err == nil || errors.Is(err, domain.ErrAudioUnreadable) {
		t.Errorf("err = %v, want a retryable error", err)
	}
}
