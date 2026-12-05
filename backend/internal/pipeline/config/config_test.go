package config

import (
	"strings"
	"testing"
)

func env(kv map[string]string) func(string) string {
	base := map[string]string{
		"TIHO_RABBITMQ_URL":  "amqp://u:p@localhost:5672/",
		"TIHO_S3_ACCESS_KEY": "test-access",
		"TIHO_S3_SECRET_KEY": "test-secret",
	}
	for k, v := range kv {
		base[k] = v
	}
	return func(k string) string { return base[k] }
}

func TestLLMPresetsDefault(t *testing.T) {
	cfg, err := Load(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"fast", "smart"} {
		if m := cfg.LLMPresets[p]; len(m) != 1 || m[0].URL != "http://localhost:8090/v1" {
			t.Errorf("preset %s = %+v", p, m)
		}
	}
}

func TestLLMPresetsChain(t *testing.T) {
	cfg, err := Load(env(map[string]string{"TIHO_LLM_PRESETS": `{"smart":[
		{"url":"http://llm-big:8080/v1","model":"big"},{"url":"https://llm-small.internal/v1","model":"small"}]}`}))
	if err != nil {
		t.Fatal(err)
	}
	m := cfg.LLMPresets["smart"]
	if len(cfg.LLMPresets) != 1 || len(m) != 2 || m[0].Name != "big" || m[1].Name != "small" {
		t.Fatalf("presets = %+v", cfg.LLMPresets)
	}
}

func TestLLMPresetsInvalid(t *testing.T) {
	for name, raw := range map[string]string{
		"not json":      `fast`,
		"empty":         `{}`,
		"bad name":      `{"Fast!":[{"url":"http://x/v1","model":"m"}]}`,
		"no models":     `{"fast":[]}`,
		"bad scheme":    `{"fast":[{"url":"file:///etc/passwd","model":"m"}]}`,
		"no host":       `{"fast":[{"url":"http:///v1","model":"m"}]}`,
		"unknown field": `{"fast":[{"url":"http://x/v1","modle":"m"}]}`,
		"no model name": `{"fast":[{"url":"http://x/v1","model":" "}]}`,
	} {
		_, err := Load(env(map[string]string{"TIHO_LLM_PRESETS": raw}))
		if err == nil || !strings.Contains(err.Error(), "TIHO_LLM_PRESETS") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}
