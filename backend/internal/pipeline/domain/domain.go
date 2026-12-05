// Package domain — правила конвейера обработки: окончательные ошибки и расчёт волны.
// Ни от чего не зависит.
package domain

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
	"math"
)

// Окончательные ошибки: повтор не поможет, пользователю сообщается код.
var (
	ErrAudioUnreadable = errors.New("audio is unreadable")
	ErrAudioTooLong    = errors.New("audio is longer than the limit")
)

// ErrRecordingGone — исходника в S3 нет: запись удалили, пока сообщение ждало в очереди. Сообщение отбрасывается.
var ErrRecordingGone = errors.New("recording original is gone")

// SampleRate — частота аудио для распознавания (16 кГц, моно, 16 бит).
const SampleRate = 16000

// PeakCount — сколько значений волны показывает список записей (контракт: не больше 80).
const PeakCount = 80

// Peaks считает волну по сырому аудио s16le: громкость (RMS) в n равных отрезках, нормированная на самый
// громкий отрезок и округлённая до тысячных. samples — число отсчётов в r. Тишина даёт нули.
func Peaks(r io.Reader, samples int64, n int) ([]float32, error) {
	if samples <= 0 || n <= 0 {
		return []float32{}, nil
	}
	n = int(min(int64(n), samples))
	sums := make([]float64, n)
	counts := make([]int64, n)
	br := bufio.NewReaderSize(r, 64<<10)
	var buf [2]byte
	for i := range samples {
		if _, err := io.ReadFull(br, buf[:]); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				break
			}
			return nil, err
		}
		v := float64(int16(binary.LittleEndian.Uint16(buf[:]))) / 32768 //nolint:gosec // перевод отсчёта
		b := int(i * int64(n) / samples)
		sums[b] += v * v
		counts[b]++
	}
	out := make([]float32, n)
	peak := 0.0
	rms := make([]float64, n)
	for i := range n {
		if counts[i] > 0 {
			rms[i] = math.Sqrt(sums[i] / float64(counts[i]))
		}
		peak = max(peak, rms[i])
	}
	if peak == 0 {
		return out, nil
	}
	for i := range n {
		out[i] = float32(math.Round(rms[i]/peak*1000) / 1000)
	}
	return out, nil
}
