package llm_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/St1cky1/tiho-recorder/backend/internal/pipeline/adapter/llm"
	"github.com/St1cky1/tiho-recorder/backend/internal/pipeline/domain"
	"github.com/St1cky1/tiho-recorder/backend/internal/pipeline/usecase"
)

func server(t *testing.T, h http.HandlerFunc) usecase.Model {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return usecase.Model{URL: s.URL + "/v1/", Name: "qwen3-4b"}
}

func reply(w http.ResponseWriter, content, finish string) {
	_ = json.NewEncoder(w).Encode(map[string]any{
		"choices": []map[string]any{{"message": map[string]string{"role": "assistant", "content": content}, "finish_reason": finish}},
	})
}

func TestCompleteSendsSchemaAndReturnsContent(t *testing.T) {
	var got map[string]any
	m := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer secret" {
			http.Error(w, "bad", http.StatusNotFound)
			return
		}
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &got)
		reply(w, `{"title":"ok"}`, "stop")
	})
	out, err := llm.New("secret", 1000).Complete(t.Context(), m, "система", "расшифровка", json.RawMessage(`{"type":"object"}`))
	if err != nil || out != `{"title":"ok"}` {
		t.Fatalf("out = %q, %v", out, err)
	}
	rf := got["response_format"].(map[string]any)
	js := rf["json_schema"].(map[string]any)
	msgs := got["messages"].([]any)
	if got["model"] != "qwen3-4b" || rf["type"] != "json_schema" || js["strict"] != true || js["schema"].(map[string]any)["type"] != "object" ||
		len(msgs) != 2 || got["max_tokens"].(float64) != 1000 || got["stream"] != false || got["tools"] != nil {
		t.Errorf("request = %v", got)
	}
}

func TestCompleteErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		h    http.HandlerFunc
		want error
	}{
		"loading model": {func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "Loading model", http.StatusServiceUnavailable)
		}, usecase.ErrModelUnavailable},
		"busy": {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTooManyRequests) }, usecase.ErrModelUnavailable},
		"context limit": {func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "context too long: Купить хлеб", http.StatusBadRequest)
		}, domain.ErrBadOutput},
		"cut answer":   {func(w http.ResponseWriter, _ *http.Request) { reply(w, `{"title":"Ку`, "length") }, domain.ErrBadOutput},
		"empty answer": {func(w http.ResponseWriter, _ *http.Request) { reply(w, " ", "stop") }, domain.ErrBadOutput},
		"not json":     {func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>")) }, domain.ErrBadOutput},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := llm.New("", 0).Complete(t.Context(), server(t, tc.h), "s", "u", json.RawMessage(`{}`))
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v", err)
			}
			if strings.Contains(err.Error(), "хлеб") {
				t.Errorf("error quotes the server body: %v", err)
			}
		})
	}

	// Сервер не отвечает вовремя.
	slow := server(t, func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(time.Second):
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := llm.New("", 0).Complete(ctx, slow, "s", "u", json.RawMessage(`{}`)); !errors.Is(err, usecase.ErrModelUnavailable) {
		t.Errorf("timeout: %v", err)
	}
	// Сервера нет.
	if _, err := llm.New("", 0).Complete(t.Context(), usecase.Model{URL: "http://127.0.0.1:1/v1"}, "s", "u", json.RawMessage(`{}`)); !errors.Is(err, usecase.ErrModelUnavailable) {
		t.Errorf("refused: %v", err)
	}
}
