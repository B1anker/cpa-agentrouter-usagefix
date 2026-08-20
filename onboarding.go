package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	maxOnboardingBodyBytes = 64 << 10
	maxUpstreamBodyBytes   = 2 << 20
	upstreamRequestTimeout = 30 * time.Second
)

type upstreamSetupRequest struct {
	UpstreamURL string `json:"upstream_url"`
	APIKey      string `json:"api_key"`
	Model       string `json:"model,omitempty"`
	Protocol    string `json:"protocol,omitempty"`
}

type discoveredModel struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name,omitempty"`
}

type discoverModelsResponse struct {
	Models  []discoveredModel `json:"models"`
	BaseURL string            `json:"base_url"`
}

type testUpstreamResponse struct {
	OK         bool   `json:"ok"`
	StatusCode int    `json:"status_code"`
	LatencyMS  int64  `json:"latency_ms"`
	BaseURL    string `json:"base_url"`
}

func (runtime *pluginRuntime) discoverModels(ctx context.Context, raw []byte) (discoverModelsResponse, error) {
	request, upstream, errRequest := parseUpstreamSetupRequest(raw, false)
	if errRequest != nil {
		return discoverModelsResponse{}, errRequest
	}
	endpoint := protocolEndpoint(upstream, request.Protocol, "models")
	httpRequest, errNewRequest := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if errNewRequest != nil {
		return discoverModelsResponse{}, errNewRequest
	}
	setProtocolHeaders(httpRequest.Header, request.APIKey, request.Protocol)

	response, errDo := runtime.doOnboardingRequest(httpRequest)
	if errDo != nil {
		return discoverModelsResponse{}, errDo
	}
	defer response.Body.Close()
	body, errRead := readLimitedResponse(response.Body)
	if errRead != nil {
		return discoverModelsResponse{}, errRead
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return discoverModelsResponse{}, upstreamStatusError(response.StatusCode, body, request.APIKey)
	}
	models, errParse := parseDiscoveredModels(body)
	if errParse != nil {
		return discoverModelsResponse{}, errParse
	}
	return discoverModelsResponse{Models: models, BaseURL: upstream.String()}, nil
}

func (runtime *pluginRuntime) testUpstream(ctx context.Context, raw []byte) (testUpstreamResponse, error) {
	request, upstream, errRequest := parseUpstreamSetupRequest(raw, true)
	if errRequest != nil {
		return testUpstreamResponse{}, errRequest
	}
	payloadBody := map[string]any{
		"model":      request.Model,
		"max_tokens": 1,
		"stream":     false,
		"messages": []map[string]string{{
			"role":    "user",
			"content": "Reply with OK.",
		}},
	}
	payload, errMarshal := json.Marshal(payloadBody)
	if errMarshal != nil {
		return testUpstreamResponse{}, errMarshal
	}
	testPath := "messages"
	if request.Protocol == "openai" {
		testPath = "chat/completions"
	}
	endpoint := protocolEndpoint(upstream, request.Protocol, testPath)
	httpRequest, errNewRequest := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(payload))
	if errNewRequest != nil {
		return testUpstreamResponse{}, errNewRequest
	}
	setProtocolHeaders(httpRequest.Header, request.APIKey, request.Protocol)
	httpRequest.Header.Set("Content-Type", "application/json")

	startedAt := time.Now()
	response, errDo := runtime.doOnboardingRequest(httpRequest)
	if errDo != nil {
		return testUpstreamResponse{}, errDo
	}
	defer response.Body.Close()
	body, errRead := readLimitedResponse(response.Body)
	if errRead != nil {
		return testUpstreamResponse{}, errRead
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return testUpstreamResponse{}, upstreamStatusError(response.StatusCode, body, request.APIKey)
	}
	return testUpstreamResponse{
		OK:         true,
		StatusCode: response.StatusCode,
		LatencyMS:  time.Since(startedAt).Milliseconds(),
		BaseURL:    upstream.String(),
	}, nil
}

func parseUpstreamSetupRequest(raw []byte, requireModel bool) (upstreamSetupRequest, *url.URL, error) {
	if len(raw) == 0 || len(raw) > maxOnboardingBodyBytes {
		return upstreamSetupRequest{}, nil, errors.New("request body is empty or too large")
	}
	var request upstreamSetupRequest
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if errDecode := decoder.Decode(&request); errDecode != nil {
		return upstreamSetupRequest{}, nil, fmt.Errorf("decode request: %w", errDecode)
	}
	request.UpstreamURL = strings.TrimSpace(request.UpstreamURL)
	request.APIKey = strings.TrimSpace(request.APIKey)
	request.Model = strings.TrimSpace(request.Model)
	request.Protocol = strings.ToLower(strings.TrimSpace(request.Protocol))
	if request.Protocol == "" {
		request.Protocol = "anthropic"
	}
	if request.Protocol != "anthropic" && request.Protocol != "openai" {
		return upstreamSetupRequest{}, nil, errors.New("protocol must be anthropic or openai")
	}
	if request.APIKey == "" {
		return upstreamSetupRequest{}, nil, errors.New("api_key is required")
	}
	if len(request.APIKey) > 16<<10 {
		return upstreamSetupRequest{}, nil, errors.New("api_key is too large")
	}
	if requireModel && request.Model == "" {
		return upstreamSetupRequest{}, nil, errors.New("model is required")
	}
	if len(request.Model) > 512 {
		return upstreamSetupRequest{}, nil, errors.New("model is too large")
	}
	upstream, errParse := url.Parse(request.UpstreamURL)
	if errParse != nil {
		return upstreamSetupRequest{}, nil, fmt.Errorf("parse upstream_url: %w", errParse)
	}
	if errValidate := validateUpstream(upstream); errValidate != nil {
		return upstreamSetupRequest{}, nil, errValidate
	}
	normalizeProtocolBaseURL(upstream, request.Protocol)
	request.UpstreamURL = upstream.String()
	return request, upstream, nil
}

func (runtime *pluginRuntime) doOnboardingRequest(request *http.Request) (*http.Response, error) {
	client := runtime.onboardingHTTPClient
	if client == nil {
		client = &http.Client{Transport: runtime.transport, Timeout: upstreamRequestTimeout}
	}
	response, errDo := client.Do(request)
	if errDo != nil {
		return nil, fmt.Errorf("upstream request failed: %w", errDo)
	}
	return response, nil
}

func setAnthropicHeaders(headers http.Header, apiKey string) {
	headers.Set("Accept", "application/json")
	headers.Set("X-Api-Key", apiKey)
	headers.Set("Anthropic-Version", "2023-06-01")
	headers.Set("User-Agent", "claude-cli/2.1.235 (external, cli)")
}

func setProtocolHeaders(headers http.Header, apiKey, protocol string) {
	if protocol == "openai" {
		headers.Set("Accept", "application/json")
		headers.Set("Authorization", "Bearer "+apiKey)
		headers.Set("User-Agent", "cpa-agentrouter-usagefix/"+version)
		return
	}
	setAnthropicHeaders(headers, apiKey)
}

func normalizeProtocolBaseURL(upstream *url.URL, protocol string) {
	path := strings.TrimRight(upstream.Path, "/")
	if protocol == "openai" {
		if !strings.HasSuffix(path, "/v1") {
			path += "/v1"
		}
	} else if strings.HasSuffix(path, "/v1") {
		path = strings.TrimSuffix(path, "/v1")
	}
	if path == "" {
		path = ""
	}
	upstream.Path = path
	upstream.RawPath = ""
}

func protocolEndpoint(upstream *url.URL, protocol, endpoint string) *url.URL {
	target := *upstream
	if protocol != "openai" {
		endpoint = joinURLPath("v1", endpoint)
	}
	target.Path = joinURLPath(upstream.Path, endpoint)
	target.RawPath = ""
	target.RawQuery = ""
	return &target
}

func readLimitedResponse(reader io.Reader) ([]byte, error) {
	limited := io.LimitReader(reader, maxUpstreamBodyBytes+1)
	body, errRead := io.ReadAll(limited)
	if errRead != nil {
		return nil, errRead
	}
	if len(body) > maxUpstreamBodyBytes {
		return nil, errors.New("upstream response is too large")
	}
	return body, nil
}

func parseDiscoveredModels(raw []byte) ([]discoveredModel, error) {
	var payload struct {
		Data []struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			DisplayName string `json:"display_name"`
		} `json:"data"`
		Models []struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			DisplayName string `json:"display_name"`
		} `json:"models"`
	}
	if errUnmarshal := json.Unmarshal(raw, &payload); errUnmarshal != nil {
		return nil, fmt.Errorf("decode models response: %w", errUnmarshal)
	}
	candidates := payload.Data
	if len(candidates) == 0 {
		candidates = payload.Models
	}
	models := make([]discoveredModel, 0, len(candidates))
	seen := make(map[string]struct{}, len(candidates))
	for _, candidate := range candidates {
		id := strings.TrimSpace(candidate.ID)
		if id == "" {
			id = strings.TrimSpace(candidate.Name)
		}
		if id == "" {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		displayName := strings.TrimSpace(candidate.DisplayName)
		if displayName == "" && strings.TrimSpace(candidate.Name) != id {
			displayName = strings.TrimSpace(candidate.Name)
		}
		models = append(models, discoveredModel{ID: id, DisplayName: displayName})
	}
	if len(models) == 0 {
		return nil, errors.New("upstream returned no models")
	}
	return models, nil
}

func upstreamStatusError(statusCode int, body []byte, secrets ...string) error {
	message := strings.TrimSpace(string(body))
	for _, secret := range secrets {
		if secret != "" {
			message = strings.ReplaceAll(message, secret, "[REDACTED]")
		}
	}
	if len(message) > 500 {
		message = message[:500]
	}
	if message == "" {
		return fmt.Errorf("upstream returned HTTP %d", statusCode)
	}
	return fmt.Errorf("upstream returned HTTP %d: %s", statusCode, message)
}
