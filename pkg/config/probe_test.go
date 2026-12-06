package config

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProbeInputModalitiesLlamaCpp(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" {
			http.NotFound(w, r)
			return
		}
		// llama.cpp-style response: id differs from the configured model id,
		// metadata lives under architecture.input_modalities.
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{
				{
					"id": "qwen4-35b-a3b",
					"architecture": map[string]any{
						"input_modalities":  []string{"text"},
						"output_modalities": []string{"text"},
					},
				},
			},
		})
	}))
	defer srv.Close()

	// Fresh cache per test: key by the unique server URL.
	modalities, ok, err := ProbeInputModalities(srv.URL, "ollama/qwen", "openai-completions", "")
	if err != nil {
		t.Fatalf("ProbeInputModalities error: %v", err)
	}
	if !ok {
		t.Fatal("expected ok=true for llama.cpp-style metadata")
	}
	if len(modalities) != 1 || modalities[0] != "text" {
		t.Fatalf("modalities = %v, want [text]", modalities)
	}
	if InputSupportsVision(modalities) {
		t.Error("InputSupportsVision([text]) = true, want false")
	}
}

func TestProbeInputModalitiesIdMatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{
				{"id": "other-model", "architecture": map[string]any{"input_modalities": []string{"text"}}},
				{"id": "target", "architecture": map[string]any{"input_modalities": []string{"text", "image"}}},
			},
		})
	}))
	defer srv.Close()

	modalities, ok, err := ProbeInputModalities(srv.URL, "target", "openai-completions", "")
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v, want ok=true", ok, err)
	}
	if len(modalities) != 2 || modalities[1] != "image" {
		t.Fatalf("modalities = %v, want [text image]", modalities)
	}
	if !InputSupportsVision(modalities) {
		t.Error("InputSupportsVision([text image]) = false, want true")
	}
}

func TestProbeInputModalitiesMultiEntryNoMatch(t *testing.T) {
	// Multi-model gateway: without an id match, another model's metadata
	// must NOT be applied.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{
				{"id": "a", "architecture": map[string]any{"input_modalities": []string{"text", "image"}}},
				{"id": "b", "architecture": map[string]any{"input_modalities": []string{"text"}}},
			},
		})
	}))
	defer srv.Close()

	_, ok, err := ProbeInputModalities(srv.URL, "unknown-model", "openai-completions", "")
	if err != nil {
		t.Fatalf("ProbeInputModalities error: %v", err)
	}
	if ok {
		t.Fatal("expected ok=false for multi-entry payload without id match")
	}
}

func TestProbeInputModalitiesNoMetadata(t *testing.T) {
	// OpenAI-style response: plain ids, no modality metadata → ok=false,
	// caller falls back to config.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{"id": "gpt-x"}},
		})
	}))
	defer srv.Close()

	_, ok, err := ProbeInputModalities(srv.URL, "gpt-x", "openai-completions", "")
	if err != nil {
		t.Fatalf("ProbeInputModalities error: %v", err)
	}
	if ok {
		t.Fatal("expected ok=false when endpoint exposes no modality metadata")
	}
}

func TestProbeInputModalitiesNonOpenAIAPI(t *testing.T) {
	_, _, err := ProbeInputModalities("http://localhost:1", "m", "codex-responses", "")
	if err == nil || !strings.Contains(err.Error(), "does not use the OpenAI /models route") {
		t.Fatalf("err = %v, want non-OpenAI API rejection", err)
	}
}
