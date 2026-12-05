// Package ffmpeg готовит аудио для конвейера: PCM 16 кГц моно для распознавания и AAC в M4A для плеера.
package ffmpeg

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"

	"github.com/St1cky1/tiho-recorder/backend/internal/pipeline/domain"
	"github.com/St1cky1/tiho-recorder/backend/internal/pipeline/usecase"
)

// inputFormats — демультиплексоры, которые ffmpeg может применить к исходнику: контейнеры, в которых пишут
// телефоны, диктофоны и мессенджеры. Остальные сотни форматов закрыты: старые версии ffmpeg узнают в мусоре
// «сырой» AMR без заголовка и выдают шум вместо ошибки, а редкие демультиплексоры — лишняя поверхность атаки
// для чужого файла. Имя демультиплексора MP4 — «mov,mp4,m4a,3gp,3g2,mj2», совпадения одного имени достаточно.
const inputFormats = "mov,mp4,m4a,3gp,matroska,webm,ogg,wav,w64,mp3,flac,aac,caf,amr,aiff"

// FFmpeg вызывает бинарник ffmpeg. Его вывод не пишется в лог: там бывают теги файла (название, автор).
type FFmpeg struct {
	Bin string // путь к ffmpeg; пусто — искать в PATH
}

var _ usecase.Audio = FFmpeg{}

// Prepare декодирует исходник один раз и пишет два файла. Читается не больше maxSeconds+1 секунды:
// слишком длинная запись не тратит время на декодирование целиком.
func (f FFmpeg) Prepare(ctx context.Context, input, dir string, maxSeconds float64) (usecase.PreparedAudio, error) {
	bin := f.Bin
	if bin == "" {
		bin = "ffmpeg"
	}
	pcm := filepath.Join(dir, "audio.pcm")
	playback := filepath.Join(dir, "playback.m4a")
	limit := strconv.FormatFloat(maxSeconds+1, 'f', 3, 64)
	cmd := exec.CommandContext(ctx, bin, //nolint:gosec // аргументы собраны здесь, путь к бинарнику из конфига
		"-nostdin", "-hide_banner", "-loglevel", "error", "-y",
		// Исходник — только локальный файл и только из списка форматов: плейлисты и ссылки внутри файла не открываются.
		"-protocol_whitelist", "file", "-format_whitelist", inputFormats,
		"-t", limit, "-i", input,
		"-map", "0:a:0", "-vn", "-sn", "-dn", "-map_metadata", "-1",
		"-ac", "1", "-ar", strconv.Itoa(domain.SampleRate), "-c:a", "pcm_s16le", "-f", "s16le", pcm,
		"-map", "0:a:0", "-vn", "-sn", "-dn", "-map_metadata", "-1",
		"-ac", "1", "-c:a", "aac", "-b:a", "64k", "-movflags", "+faststart", "-f", "mp4", playback,
	)
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return usecase.PreparedAudio{}, ctx.Err()
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return usecase.PreparedAudio{}, fmt.Errorf("%w: ffmpeg exit code %d", domain.ErrAudioUnreadable, exit.ExitCode())
		}
		return usecase.PreparedAudio{}, fmt.Errorf("run ffmpeg: %w", err) // бинарника нет — сбой окружения, не файла
	}
	st, err := os.Stat(pcm)
	if err != nil {
		return usecase.PreparedAudio{}, err
	}
	samples := st.Size() / 2
	if samples == 0 {
		return usecase.PreparedAudio{}, fmt.Errorf("%w: no audio samples", domain.ErrAudioUnreadable)
	}
	if float64(samples)/domain.SampleRate > maxSeconds {
		return usecase.PreparedAudio{}, domain.ErrAudioTooLong
	}
	return usecase.PreparedAudio{PCMPath: pcm, Samples: samples, PlaybackPath: playback}, nil
}
