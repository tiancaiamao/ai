package config

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/tiancaiamao/ai/pkg/auth"
)

// capabilityProbeTimeout bounds each modality probe. Kept short so startup
// only delays by this amount when the endpoint is unreachable; probe results
// are cached per base URL + model id for the process lifetime.
const capabilityProbeTimeout = 2 * time.Second

var (
	capabilityProbeMu    sync.Mutex
	capabilityProbeCache = map[string]probeResult{}
)

type probeResult struct {
	modalities []string
	ok         bool
}

// ProbeInputModalities asks the endpoint's OpenAI-compatible /models route
// for the model's declared input modalities. Only some self-hosted servers
// expose this metadata (llama.cpp reports architecture.input_modalities);
// for everything else it returns ok=false and the models.json entry stays
// authoritative. Results are cached per base URL + model id; transport errors
// are returned but never fatal for callers (they should fall back to config).
func ProbeInputModalities(baseURL, modelID, api, proxyURL string) ([]string, bool, error) {
	baseURL = strings.TrimSpace(baseURL)
	if baseURL == "" {
		return nil, false, fmt.Errorf("empty base URL")
	}
	switch strings.TrimSpace(api) {
	case "", "openai-completions":
	default:
		return nil, false, fmt.Errorf("api %q does not use the OpenAI /models route", api)
	}

	cacheKey := baseURL + "\x00" + modelID
	capabilityProbeMu.Lock()
	cached, hit := capabilityProbeCache[cacheKey]
	capabilityProbeMu.Unlock()
	if hit {
		return cached.modalities, cached.ok, nil
	}

	modalities, ok, err := fetchInputModalities(baseURL, modelID, proxyURL)
	if err != nil {
		modalities, ok = nil, false
	}
	capabilityProbeMu.Lock()
	capabilityProbeCache[cacheKey] = probeResult{modalities: modalities, ok: ok}
	capabilityProbeMu.Unlock()
	return modalities, ok, nil
}

func fetchInputModalities(baseURL, modelID, proxyURL string) ([]string, bool, error) {
	url := strings.TrimSuffix(baseURL, "/") + "/models"
	client, err := auth.NewHTTPClient(proxyURL)
	if err != nil {
		return nil, false, err
	}
	client.Timeout = capabilityProbeTimeout
	resp, err := client.Get(url)
	if err != nil {
		return nil, false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("GET %s: status %d", url, resp.StatusCode)
	}

	var payload struct {
		Data []struct {
			ID string `json:"id"`
			// llama.cpp reports modality metadata under "architecture".
			Architecture struct {
				InputModalities []string `json:"input_modalities"`
			} `json:"architecture"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, false, err
	}

	// Prefer the entry matching the configured model id; fall back to the
	// single entry carrying metadata (single-model servers like llama.cpp
	// often report a different id than models.json). Multi-entry payloads
	// without an id match carry no reliable signal.
	var fallback []string
	for _, entry := range payload.Data {
		if len(entry.Architecture.InputModalities) == 0 {
			continue
		}
		if entry.ID == modelID {
			return entry.Architecture.InputModalities, true, nil
		}
		fallback = entry.Architecture.InputModalities
	}
	if fallback != nil && len(payload.Data) == 1 {
		return fallback, true, nil
	}
	return nil, false, nil
}

// InputSupportsVision reports whether a list of input modality strings
// includes image support.
func InputSupportsVision(inputs []string) bool {
	return supportsVision(inputs)
}
