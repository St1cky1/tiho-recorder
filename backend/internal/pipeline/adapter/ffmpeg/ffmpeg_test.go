package ffmpeg_test

import (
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
	// WAV, AAC из iPhone и OGG/Opus из мессенджеров.
	for name, codec := range map[string][]string{"tone.wav": nil, "tone.m4a": {"-c:a", "aac"}, "tone.ogg": {"-c:a", "libopus"}} {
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
	if _, err := (ffmpeg.FFmpeg{Bin: "/nonexistent/ffmpeg"}).Prepare(t.Context(), long, t.TempDir(), 60); err == nil || errors.Is(err, domain.ErrAudioUnreadable) {
		t.Errorf("missing binary must be an environment error, got %v", err)
	}
}
