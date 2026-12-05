package usecase_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/St1cky1/tiho-recorder/backend/internal/events"
	"github.com/St1cky1/tiho-recorder/backend/internal/pipeline/domain"
	"github.com/St1cky1/tiho-recorder/backend/internal/pipeline/usecase"
)

type objects struct {
	mu      sync.Mutex
	missing bool
	files   map[string][]byte
	types   map[string]string
}

func (o *objects) Download(_ context.Context, key, path string) error {
	if o.missing {
		return usecase.ErrObjectNotFound
	}
	return os.WriteFile(path, []byte("исходник "+key), 0o600)
}

func (o *objects) Upload(ctx context.Context, key, path, ct string) (int64, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	return int64(len(data)), o.Put(ctx, key, data, ct)
}

func (o *objects) Put(_ context.Context, key string, data []byte, ct string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.files[key], o.types[key] = data, ct
	return nil
}

func (o *objects) Read(_ context.Context, key string, _ int64) ([]byte, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if data, ok := o.files[key]; ok && !o.missing {
		return data, nil
	}
	return nil, usecase.ErrObjectNotFound
}

type audio struct {
	err     error
	samples int64
}

func (a audio) Prepare(_ context.Context, input, dir string, _ float64) (usecase.PreparedAudio, error) {
	if a.err != nil {
		return usecase.PreparedAudio{}, a.err
	}
	if _, err := os.Stat(input); err != nil {
		return usecase.PreparedAudio{}, err
	}
	pcm, playback := filepath.Join(dir, "audio.pcm"), filepath.Join(dir, "playback.m4a")
	_ = os.WriteFile(pcm, make([]byte, a.samples*2), 0o600)
	_ = os.WriteFile(playback, []byte("m4a-bytes"), 0o600)
	return usecase.PreparedAudio{PCMPath: pcm, Samples: a.samples, PlaybackPath: playback}, nil
}

type recognizer struct {
	err      error
	segments []events.Segment
}

func (r recognizer) Transcribe(_ context.Context, pcm, _ string, progress func(float64)) (usecase.Transcript, error) {
	if _, err := os.Stat(pcm); err != nil {
		return usecase.Transcript{}, err
	}
	if r.err != nil {
		return usecase.Transcript{}, r.err
	}
	progress(0.5)
	progress(1)
	return usecase.Transcript{Language: "ru", Model: "fake", Segments: r.segments}, nil
}

type message struct {
	topic, id string
	body      []byte
}

type publisher struct {
	mu   sync.Mutex
	msgs []message
}

func (p *publisher) Publish(_ context.Context, topic, id string, body []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.msgs = append(p.msgs, message{topic, id, body})
	return nil
}

func (p *publisher) topics() []string {
	var out []string
	for _, m := range p.msgs {
		out = append(out, m.topic)
	}
	return out
}

func (p *publisher) last(t *testing.T, topic string, v any) message {
	t.Helper()
	for i := len(p.msgs) - 1; i >= 0; i-- {
		if p.msgs[i].topic == topic {
			if err := json.Unmarshal(p.msgs[i].body, v); err != nil {
				t.Fatal(err)
			}
			return p.msgs[i]
		}
	}
	t.Fatalf("no %s in %v", topic, p.topics())
	return message{}
}

type fixture struct {
	objects *objects
	pub     *publisher
	req     events.STTRequest
	work    string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	uid, rid := uuid.New(), uuid.New()
	return &fixture{
		objects: &objects{files: map[string][]byte{}, types: map[string]string{}},
		pub:     &publisher{},
		work:    t.TempDir(),
		req: events.STTRequest{
			RecordingID: rid, UserID: uid, Version: 3, S3Key: events.RecordingPrefix(uid, rid) + "original",
			ContentType: "audio/mp4", ModelPreset: "fast", RequestedAt: time.Now(),
		},
	}
}

func (f *fixture) transcriber(a usecase.Audio, r usecase.Recognizer) *usecase.Transcriber {
	return usecase.NewTranscriber(f.objects, a, r, f.pub, usecase.TranscriberConfig{
		MaxDurationSeconds: 2700, WorkDir: f.work, ProgressEvery: time.Nanosecond,
	}, slog.New(slog.DiscardHandler), nil)
}

func TestTranscribeSuccess(t *testing.T) {
	f := newFixture(t)
	segs := []events.Segment{{Start: 0, End: 1.5, Text: "Купить хлеб"}}
	tr := f.transcriber(audio{samples: 48000}, recognizer{segments: segs})
	if err := tr.Handle(t.Context(), f.req, false); err != nil {
		t.Fatal(err)
	}

	topics := f.pub.topics()
	if topics[0] != events.STTProgress || topics[len(topics)-1] != events.STTCompleted {
		t.Fatalf("published = %v", topics)
	}
	var res events.STTResult
	msg := f.pub.last(t, events.STTCompleted, &res)
	if msg.id != events.ResultMessageID(events.STTCompleted, f.req.RecordingID, 3) {
		t.Errorf("message id = %s", msg.id)
	}
	prefix := events.DerivedPrefix(f.req.UserID, f.req.RecordingID, 3)
	if res.Version != 3 || res.DurationSeconds != 3 || res.PlaybackKey != prefix+"playback.m4a" || res.PlaybackBytes != 9 ||
		res.TranscriptKey != prefix+"transcript.json" {
		t.Errorf("result = %+v", res)
	}
	if f.objects.types[res.PlaybackKey] != "audio/mp4" {
		t.Errorf("playback content type = %q", f.objects.types[res.PlaybackKey])
	}
	var art events.TranscriptArtifact
	if err := json.Unmarshal(f.objects.files[res.TranscriptKey], &art); err != nil {
		t.Fatal(err)
	}
	if len(art.Segments) != 1 || art.Segments[0].Text != "Купить хлеб" || art.Language != "ru" || len(art.Peaks) != 80 {
		t.Errorf("artifact = %+v", art)
	}
	// В событиях только идентификаторы и числа: текста расшифровки там нет.
	for _, m := range f.pub.msgs {
		if strings.Contains(string(m.body), "хлеб") {
			t.Errorf("%s carries transcript text: %s", m.topic, m.body)
		}
	}
	if entries, _ := os.ReadDir(f.work); len(entries) != 0 {
		t.Errorf("work dir not cleaned: %v", entries)
	}
}

func TestTranscribeFailures(t *testing.T) {
	transient := errors.New("stt: Unavailable")
	for name, tc := range map[string]struct {
		audio    usecase.Audio
		stt      usecase.Recognizer
		missing  bool
		final    bool
		wantErr  bool
		wantCode string // "" — stt.failed не публикуется
	}{
		"recording deleted":         {audio: audio{samples: 16000}, missing: true},
		"unreadable":                {audio: audio{err: domain.ErrAudioUnreadable}, wantCode: events.CodeAudioUnreadable},
		"too long":                  {audio: audio{err: domain.ErrAudioTooLong}, wantCode: events.CodeAudioTooLong},
		"stt rejects audio":         {audio: audio{samples: 16000}, stt: recognizer{err: domain.ErrAudioUnreadable}, wantCode: events.CodeAudioUnreadable},
		"stt down, will retry":      {audio: audio{samples: 16000}, stt: recognizer{err: transient}, wantErr: true},
		"stt down on final attempt": {audio: audio{samples: 16000}, stt: recognizer{err: transient}, final: true, wantCode: events.CodeInternal},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.objects.missing = tc.missing
			r := tc.stt
			if r == nil {
				r = recognizer{}
			}
			err := f.transcriber(tc.audio, r).Handle(t.Context(), f.req, tc.final)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v", err)
			}
			for _, topic := range f.pub.topics() {
				if topic == events.STTCompleted {
					t.Fatal("must not complete")
				}
			}
			if tc.wantCode == "" {
				for _, topic := range f.pub.topics() {
					if topic == events.STTFailed {
						t.Fatal("must not fail the recording")
					}
				}
				return
			}
			var fail events.STTFailure
			msg := f.pub.last(t, events.STTFailed, &fail)
			if fail.Code != tc.wantCode || fail.Version != 3 || msg.id != events.ResultMessageID(events.STTFailed, f.req.RecordingID, 3) {
				t.Errorf("failure = %+v, id %s", fail, msg.id)
			}
		})
	}
}

func TestTranscribeRejectsMalformedRequest(t *testing.T) {
	f := newFixture(t)
	f.req.Version = 0
	if err := f.transcriber(audio{}, recognizer{}).Handle(t.Context(), f.req, false); !errors.Is(err, usecase.ErrBadRequest) {
		t.Errorf("err = %v", err)
	}
}
