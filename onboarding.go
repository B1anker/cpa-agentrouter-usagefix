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
	defaultClaudeUserAgent = "claude-cli/2.1.235 (external, cli)"
	defaultCodexUserAgent  = "codex_exec/0.173.0"
	defaultCodexOriginator = "codex_exec"
)

type upstreamSetupRequest struct {
	UpstreamURL string `json:"upstream_url"`
	APIKey      string `json:"api_key"`
	Model       string `json:"model,omitempty"`
	Protocol    string `json:"protocol,omitempty"`
	UserAgent   string `json:"user_agent,omitempty"`
	Originator  string `json:"originator,omitempty"`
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
	if request.Protocol == "gemini" {
		setTestClientHeaders(httpRequest.Header, request, nil)
	}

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
	if request.Protocol == "gemini" {
		for i := range models {
			models[i].ID = strings.TrimPrefix(models[i].ID, "models/")
		}
	}
	return discoverModelsResponse{Models: models, BaseURL: upstream.String()}, nil
}

func (runtime *pluginRuntime) testUpstream(ctx context.Context, raw []byte, incoming http.Header) (testUpstreamResponse, error) {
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
	testPath := "messages"
	switch request.Protocol {
	case "codex":
		testPath = "responses"
		payloadBody = map[string]any{
			"model":             request.Model,
			"max_output_tokens": 128,
			"stream":            false,
			"input": []map[string]string{{
				"role":    "user",
				"content": "Reply with OK.",
			}},
		}
	case "openai":
		testPath = "chat/completions"
		payloadBody["max_tokens"] = 128
	case "gemini":
		model := strings.TrimPrefix(request.Model, "models/")
		if model == "" || strings.ContainsAny(model, "/\\:?#") {
			return testUpstreamResponse{}, errors.New("invalid Gemini model name")
		}
		testPath = "models/" + model + ":generateContent"
		payloadBody = map[string]any{
			"contents": []map[string]any{{
				"role":  "user",
				"parts": []map[string]string{{"text": "Reply with only OK."}},
			}},
			"generationConfig": map[string]int{"maxOutputTokens": 192},
		}
	}
	payload, errMarshal := json.Marshal(payloadBody)
	if errMarshal != nil {
		return testUpstreamResponse{}, errMarshal
	}
	endpoint := protocolEndpoint(upstream, request.Protocol, testPath)
	httpRequest, errNewRequest := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(payload))
	if errNewRequest != nil {
		return testUpstreamResponse{}, errNewRequest
	}
	setProtocolHeaders(httpRequest.Header, request.APIKey, request.Protocol)
	setTestClientHeaders(httpRequest.Header, request, incoming)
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
	if request.Protocol == "codex" {
		var result struct {
			Status string `json:"status"`
			Output []struct {
				Content []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
			} `json:"output"`
		}
		if json.Unmarshal(body, &result) != nil || result.Status != "completed" {
			return testUpstreamResponse{}, errors.New("upstream did not return a completed Responses output")
		}
		found := false
		for _, item := range result.Output {
			for _, part := range item.Content {
				if part.Type == "output_text" && strings.TrimSpace(part.Text) != "" {
					found = true
				}
			}
		}
		if !found {
			return testUpstreamResponse{}, errors.New("upstream did not return a Responses text reply")
		}
	}
	if request.Protocol == "openai" {
		var result struct {
			Choices []struct {
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
			} `json:"choices"`
		}
		if json.Unmarshal(body, &result) != nil || len(result.Choices) == 0 || strings.TrimSpace(result.Choices[0].Message.Content) == "" {
			return testUpstreamResponse{}, errors.New("upstream did not return a Chat Completions reply")
		}
	}
	if request.Protocol == "gemini" && !hasGeminiText(body) {
		return testUpstreamResponse{}, errors.New("upstream did not return a Gemini text reply")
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
	switch request.Protocol {
	case "anthropic", "openai", "codex", "gemini":
	default:
		return upstreamSetupRequest{}, nil, errors.New("protocol must be anthropic, openai, codex, or gemini")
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
	headers.Set("User-Agent", defaultClaudeUserAgent)
}

func setProtocolHeaders(headers http.Header, apiKey, protocol string) {
	if protocol == "gemini" {
		headers.Set("Accept", "application/json")
		headers.Set("X-Goog-Api-Key", apiKey)
		headers.Set("User-Agent", "cpa-agentrouter-usagefix/"+version)
		return
	}
	if protocol == "openai" || protocol == "codex" {
		headers.Set("Accept", "application/json")
		headers.Set("Authorization", "Bearer "+apiKey)
		headers.Set("User-Agent", "cpa-agentrouter-usagefix/"+version)
		return
	}
	setAnthropicHeaders(headers, apiKey)
}

func setTestClientHeaders(headers http.Header, request upstreamSetupRequest, incoming http.Header) {
	incomingUA := literalTestHeader(incoming.Get("User-Agent"))
	userAgent := literalTestHeader(request.UserAgent)
	switch request.Protocol {
	case "gemini":
		if request.UpstreamURL == "https://agentrouter.org" {
			headers.Set("User-Agent", defaultCodexUserAgent)
			headers.Set("originator", defaultCodexOriginator)
		}
	case "openai":
		if request.UpstreamURL == "https://agentrouter.org/v1" {
			headers.Set("User-Agent", defaultCodexUserAgent)
			headers.Set("originator", defaultCodexOriginator)
		}
	case "codex":
		isCodex := strings.HasPrefix(incomingUA, "codex_exec/") || strings.HasPrefix(incomingUA, "codex_cli_rs/") || strings.HasPrefix(incomingUA, "codex/")
		if userAgent == "" && isCodex {
			userAgent = incomingUA
		}
		originator := literalTestHeader(request.Originator)
		if originator == "" {
			originator = literalTestHeader(incoming.Get("originator"))
		}
		if originator == "" && isCodex && userAgent == incomingUA {
			originator, _, _ = strings.Cut(incomingUA, "/")
		}
		if originator == "" {
			originator = defaultCodexOriginator
		}
		headers.Set("User-Agent", defaultCodexUserAgent)
		headers.Set("originator", originator)
	case "anthropic":
		if userAgent == "" && strings.HasPrefix(incomingUA, "claude-cli/") {
			userAgent = incomingUA
		}
	}
	if userAgent != "" {
		headers.Set("User-Agent", userAgent)
	}
}

func literalTestHeader(raw string) string {
	value := strings.TrimSpace(raw)
	if strings.HasPrefix(value, "$") || len(value) > 1024 || strings.ContainsAny(value, "\r\n\x00") {
		return ""
	}
	return value
}

func normalizeProtocolBaseURL(upstream *url.URL, protocol string) {
	path := strings.TrimRight(upstream.Path, "/")
	if protocol == "gemini" {
		path = strings.TrimSuffix(path, "/v1beta")
	}
	if protocol == "openai" || protocol == "codex" {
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
	switch protocol {
	case "gemini":
		endpoint = joinURLPath("v1beta", endpoint)
	case "anthropic":
		endpoint = joinURLPath("v1", endpoint)
	}
	target.Path = joinURLPath(upstream.Path, endpoint)
	target.RawPath = ""
	target.RawQuery = ""
	return &target
}

func hasGeminiText(body []byte) bool {
	var reply struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text    string `json:"text"`
					Thought bool   `json:"thought"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if json.Unmarshal(body, &reply) != nil {
		return false
	}
	for _, candidate := range reply.Candidates {
		for _, part := range candidate.Content.Parts {
			if !part.Thought && strings.TrimSpace(part.Text) != "" {
				return true
			}
		}
	}
	return false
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
	message := strings.TrimSpace(upstreamErrorMessage(body))
	for _, secret := range secrets {
		if secret != "" {
			message = strings.ReplaceAll(message, secret, "[REDACTED]")
		}
	}
	if len(message) > 500 {
		message = strings.ToValidUTF8(message[:500], "")
	}
	if message == "" {
		return fmt.Errorf("upstream returned HTTP %d", statusCode)
	}
	return fmt.Errorf("upstream returned HTTP %d: %s", statusCode, message)
}

func upstreamErrorMessage(body []byte) string {
	var payload struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
	}
	if json.Unmarshal(body, &payload) == nil {
		var details struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(payload.Error, &details) == nil && strings.TrimSpace(details.Message) != "" {
			return details.Message
		}
		if strings.TrimSpace(payload.Message) != "" {
			return payload.Message
		}
		var message string
		if json.Unmarshal(payload.Error, &message) == nil && strings.TrimSpace(message) != "" {
			return message
		}
	}
	return string(body)
}
