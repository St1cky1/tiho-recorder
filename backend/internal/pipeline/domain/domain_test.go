package domain_test

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/St1cky1/tiho-recorder/backend/internal/pipeline/domain"
)

func pcm(samples ...int16) []byte {
	var b bytes.Buffer
	for _, s := range samples {
		_ = binary.Write(&b, binary.LittleEndian, s)
	}
	return b.Bytes()
}

func TestPeaks(t *testing.T) {
	// Первая половина тихая, вторая громкая: волна 0.5 → 1.
	var samples []int16
	for range 800 {
		samples = append(samples, 1000, -1000)
	}
	for range 800 {
		samples = append(samples, 2000, -2000)
	}
	got, err := domain.Peaks(bytes.NewReader(pcm(samples...)), int64(len(samples)), 4)
	if err != nil {
		t.Fatal(err)
	}
	want := []float32{0.5, 0.5, 1, 1}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("peaks = %v, want %v", got, want)
		}
	}

	silence, _ := domain.Peaks(bytes.NewReader(make([]byte, 400)), 200, 80)
	if len(silence) != 80 || silence[0] != 0 {
		t.Errorf("silence = %v", silence)
	}
	short, _ := domain.Peaks(bytes.NewReader(pcm(100, 200, 300)), 3, 80)
	if len(short) != 3 || short[2] != 1 {
		t.Errorf("short = %v", short)
	}
	empty, _ := domain.Peaks(bytes.NewReader(nil), 0, 80)
	if len(empty) != 0 {
		t.Errorf("empty = %v", empty)
	}
}
