package ffmpeg_test

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/St1cky1/tiho-recorder/backend/internal/pipeline/adapter/ffmpeg"
	"github.com/St1cky1/tiho-recorder/backend/internal/pipeline/domain"
)

func needFFmpeg(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("ffmpeg is required in CI")
		}
		t.Skip("ffmpeg not installed")
	}
}

// synth делает синтетическую запись: тон 440 Гц (вымышленные данные) в нужном контейнере.
func synth(t *testing.T, name string, seconds int, extra ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	args := append([]string{"-nostdin", "-loglevel", "error", "-f", "lavfi", "-i",
		"sine=frequency=440:sample_rate=44100:duration=" + strconv.Itoa(seconds), "-ac", "2"}, extra...)
	args = append(args, path)
	if out, err := exec.CommandContext(t.Context(), "ffmpeg", args...).CombinedOutput(); err != nil {
		t.Fatalf("synth: %v: %s", err, out)
	}
	return path
}

func TestPrepareDecodesAndMakesPlaybackCopy(t *testing.T) {
	needFFmpeg(t)
	// WAV, AAC из iPhone, OGG/Opus из мессенджеров, WebM из браузера, FLAC, CAF и 3GP.
	for name, codec := range map[string][]string{
		"tone.wav": nil, "tone.m4a": {"-c:a", "aac"}, "tone.ogg": {"-c:a", "libopus"}, "tone.webm": {"-c:a", "libopus"},
		"tone.flac": nil, "tone.caf": {"-c:a", "pcm_s16le"}, "tone.3gp": {"-c:a", "aac", "-ar", "16000", "-ac", "1"},
	} {
		t.Run(name, func(t *testing.T) {
			in := synth(t, name, 3, codec...)
			got, err := ffmpeg.FFmpeg{}.Prepare(t.Context(), in, t.TempDir(), 60)
			if err != nil {
				t.Fatal(err)
			}
			// 3 с при 16 кГц; у сжатых форматов допускаем пару кадров задержки кодека.
			if d := got.DurationSeconds(domain.SampleRate); d < 2.95 || d > 3.1 {
				t.Errorf("duration = %.3f s", d)
			}
			st, err := os.Stat(got.PlaybackPath)
			if err != nil || st.Size() < 1000 {
				t.Fatalf("playback copy: %v %v", st, err)
			}
			// Копия для плеера — AAC в MP4 (ftyp в начале файла).
			head := make([]byte, 12)
			f, _ := os.Open(got.PlaybackPath)
			_, _ = f.Read(head)
			_ = f.Close()
			if string(head[4:8]) != "ftyp" {
				t.Errorf("playback is not MP4: % x", head)
			}
		})
	}
}

func TestPrepareRejectsLongAndBrokenFiles(t *testing.T) {
	needFFmpeg(t)
	long := synth(t, "long.wav", 5)
	if _, err := (ffmpeg.FFmpeg{}).Prepare(t.Context(), long, t.TempDir(), 3); !errors.Is(err, domain.ErrAudioTooLong) {
		t.Errorf("long: err = %v", err)
	}
	broken := filepath.Join(t.TempDir(), "broken.m4a")
	if err := os.WriteFile(broken, []byte("это не аудио, а текст"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := (ffmpeg.FFmpeg{}).Prepare(t.Context(), broken, t.TempDir(), 60); !errors.Is(err, domain.ErrAudioUnreadable) {
		t.Errorf("broken: err = %v", err)
	}
	// ffmpeg 6.x узнаёт в этом тексте «сырой» AMR-NB и декодирует 5 с шума; список форматов это закрывает.
	rawAMR := filepath.Join(t.TempDir(), "raw.m4a")
	if err := os.WriteFile(rawAMR, bytes.Repeat([]byte("не аудио "), 500), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := (ffmpeg.FFmpeg{}).Prepare(t.Context(), rawAMR, t.TempDir(), 60); !errors.Is(err, domain.ErrAudioUnreadable) {
		t.Errorf("raw amr: err = %v", err)
	}
	// Настоящий звук, но в формате вне списка (Sun AU) — тоже отказ.
	au := synth(t, "tone.au", 1)
	if _, err := (ffmpeg.FFmpeg{}).Prepare(t.Context(), au, t.TempDir(), 60); !errors.Is(err, domain.ErrAudioUnreadable) {
		t.Errorf("au: err = %v", err)
	}
	if _, err := (ffmpeg.FFmpeg{Bin: "/nonexistent/ffmpeg"}).Prepare(t.Context(), long, t.TempDir(), 60); err == nil || errors.Is(err, domain.ErrAudioUnreadable) {
		t.Errorf("missing binary must be an environment error, got %v", err)
	}
}
