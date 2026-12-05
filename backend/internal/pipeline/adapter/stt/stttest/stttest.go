// Package stttest — фейковый сервис распознавания по настоящему gRPC для тестов: проверяет протокол
// (config первым, PCM 16 кГц) и отвечает заданными сегментами. Используется только из *_test.go.
package stttest

import (
	"errors"
	"io"
	"net"
	"sync"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/St1cky1/tiho-recorder/backend/internal/pipeline/adapter/stt/sttv1"
)

// Segment — ответ фейка; доли — от длительности полученного аудио.
type Segment struct {
	From, To float64 // 0..1
	Text     string
}

// Request — что фейк получил.
type Request struct {
	Config *sttv1.TranscribeConfig
	Bytes  int
}

// Server — фейковый SpeechToTextService.
type Server struct {
	sttv1.UnimplementedSpeechToTextServiceServer

	mu       sync.Mutex
	segments []Segment
	fail     codes.Code
	requests []Request
}

// Start поднимает фейк на свободном порту localhost и возвращает его адрес.
func Start(t testing.TB, segments ...Segment) (*Server, string) {
	t.Helper()
	lis, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{segments: segments}
	g := grpc.NewServer()
	sttv1.RegisterSpeechToTextServiceServer(g, s)
	go func() { _ = g.Serve(lis) }()
	t.Cleanup(g.Stop)
	return s, lis.Addr().String()
}

// FailWith — следующие вызовы завершаются статусом code (codes.OK — снова отвечать сегментами).
func (s *Server) FailWith(code codes.Code) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fail = code
}

// Requests — полученные запросы.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.requests...)
}

func (s *Server) Transcribe(stream grpc.BidiStreamingServer[sttv1.TranscribeRequest, sttv1.TranscribeResponse]) error {
	first, err := stream.Recv()
	if err != nil {
		return err
	}
	cfg := first.GetConfig()
	if cfg == nil || cfg.GetEncoding() != sttv1.AudioEncoding_AUDIO_ENCODING_PCM_S16LE || cfg.GetSampleRateHz() != 16000 {
		return status.Error(codes.InvalidArgument, "bad config")
	}
	n := 0
	for {
		msg, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if msg.GetConfig() != nil {
			return status.Error(codes.InvalidArgument, "config twice")
		}
		n += len(msg.GetAudio())
	}
	s.mu.Lock()
	s.requests = append(s.requests, Request{Config: cfg, Bytes: n})
	fail, segments := s.fail, s.segments
	s.mu.Unlock()
	if fail != codes.OK {
		return status.Error(fail, "fake failure")
	}
	if n == 0 {
		return status.Error(codes.InvalidArgument, "empty audio")
	}
	dur := float64(n/2) / 16000
	send := func(r *sttv1.TranscribeResponse) error { return stream.Send(r) }
	if err := send(&sttv1.TranscribeResponse{Event: &sttv1.TranscribeResponse_Progress{Progress: &sttv1.Progress{Fraction: 0}}}); err != nil {
		return err
	}
	for _, seg := range segments {
		if err := send(&sttv1.TranscribeResponse{Event: &sttv1.TranscribeResponse_Segment{Segment: &sttv1.Segment{
			StartSeconds: seg.From * dur, EndSeconds: seg.To * dur, Text: seg.Text,
		}}}); err != nil {
			return err
		}
		if err := send(&sttv1.TranscribeResponse{Event: &sttv1.TranscribeResponse_Progress{Progress: &sttv1.Progress{Fraction: float32(seg.To)}}}); err != nil {
			return err
		}
	}
	lang := cfg.GetLanguage()
	if lang == "" {
		lang = "ru"
	}
	return send(&sttv1.TranscribeResponse{Event: &sttv1.TranscribeResponse_Done{Done: &sttv1.TranscribeDone{
		Language: lang, Model: "fake-stt", AudioSeconds: dur,
	}}})
}
