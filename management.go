package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

const managementRoutePrefix = "/v0/management/plugins/agentrouter-usagefix"

type managementRoute struct {
	Method      string `json:"method"`
	Path        string `json:"path"`
	Description string `json:"description,omitempty"`
}

type resourceRoute struct {
	Path        string `json:"path"`
	Menu        string `json:"menu,omitempty"`
	Description string `json:"description,omitempty"`
}

type managementRegistrationResponse struct {
	Routes    []managementRoute `json:"routes,omitempty"`
	Resources []resourceRoute   `json:"resources,omitempty"`
}

type managementRequest struct {
	Method  string              `json:"method"`
	Path    string              `json:"path"`
	Headers http.Header         `json:"headers"`
	Query   map[string][]string `json:"query"`
	Body    []byte              `json:"body"`
}

type managementResponse struct {
	StatusCode int         `json:"status_code"`
	Headers    http.Header `json:"headers,omitempty"`
	Body       []byte      `json:"body,omitempty"`
}

type runtimeStatus struct {
	Plugin                 string `json:"plugin"`
	Version                string `json:"version"`
	Active                 bool   `json:"active"`
	Listen                 string `json:"listen,omitempty"`
	Upstream               string `json:"upstream,omitempty"`
	StartedAt              string `json:"started_at,omitempty"`
	LastError              string `json:"last_error,omitempty"`
	BootstrapRetries       int    `json:"bootstrap_retries"`
	RetryAttempts          uint64 `json:"retry_attempts"`
	UpstreamStatusErrors   uint64 `json:"upstream_status_errors"`
	ThinkingBlocksStripped uint64 `json:"thinking_blocks_stripped"`
	LastUpstreamErrorAt    string `json:"last_upstream_error_at,omitempty"`
	LastUpstreamStatus     int    `json:"last_upstream_status,omitempty"`
	LastUpstreamRequestID  string `json:"last_upstream_request_id,omitempty"`
	LastUpstreamTraceID    string `json:"last_upstream_trace_id,omitempty"`
	Requests               uint64 `json:"requests"`
	UpstreamErrors         uint64 `json:"upstream_errors"`
	SSEResponses           uint64 `json:"sse_responses"`
	SSELines               uint64 `json:"sse_lines"`
	RewrittenLines         uint64 `json:"rewritten_lines"`
	ParseFailures          uint64 `json:"parse_failures"`
	ActiveStreams          int64  `json:"active_streams"`
}

func managementRegistration() managementRegistrationResponse {
	return managementRegistrationResponse{
		Routes: []managementRoute{
			{
				Method:      http.MethodGet,
				Path:        managementRoutePrefix + "/status",
				Description: "Return the embedded AgentRouter SSE sidecar status and rewrite counters.",
			},
			{
				Method:      http.MethodPost,
				Path:        managementRoutePrefix + "/discover-models",
				Description: "Discover models from an Anthropic-compatible upstream.",
			},
			{
				Method:      http.MethodPost,
				Path:        managementRoutePrefix + "/test-upstream",
				Description: "Test connectivity to the selected model using the requested protocol.",
			},
		},
		Resources: []resourceRoute{{
			Path:        "/status",
			Menu:        "AgentRouter 接入",
			Description: "发现模型并接入 Claude 或 Codex 提供商。",
		}},
	}
}

func (runtime *pluginRuntime) handleManagement(raw []byte) ([]byte, error) {
	var request managementRequest
	if errUnmarshal := json.Unmarshal(raw, &request); errUnmarshal != nil {
		return nil, errUnmarshal
	}
	path := strings.TrimRight(strings.TrimSpace(request.Path), "/")
	method := strings.ToUpper(strings.TrimSpace(request.Method))
	status := runtime.status()

	if method == http.MethodGet && strings.HasSuffix(path, "/status") {
		if strings.Contains(path, "/v0/resource/") {
			return okEnvelope(managementResponse{
				StatusCode: http.StatusOK,
				Headers: http.Header{
					"Content-Type":           []string{"text/html; charset=utf-8"},
					"Cache-Control":          []string{"no-store"},
					"Referrer-Policy":        []string{"no-referrer"},
					"X-Content-Type-Options": []string{"nosniff"},
				},
				Body: []byte(statusPage(status)),
			})
		}
		body, errMarshal := json.MarshalIndent(status, "", "  ")
		if errMarshal != nil {
			return nil, errMarshal
		}
		return okEnvelope(managementResponse{
			StatusCode: http.StatusOK,
			Headers:    http.Header{"Content-Type": []string{"application/json; charset=utf-8"}},
			Body:       body,
		})
	}
	if method == http.MethodPost && strings.HasSuffix(path, "/discover-models") {
		ctx, cancel := context.WithTimeout(context.Background(), upstreamRequestTimeout)
		defer cancel()
		result, errDiscover := runtime.discoverModels(ctx, request.Body)
		if errDiscover != nil {
			return jsonManagementResponse(http.StatusBadGateway, map[string]any{
				"error":   "model_discovery_failed",
				"message": errDiscover.Error(),
			})
		}
		return jsonManagementResponse(http.StatusOK, result)
	}
	if method == http.MethodPost && strings.HasSuffix(path, "/test-upstream") {
		ctx, cancel := context.WithTimeout(context.Background(), upstreamRequestTimeout)
		defer cancel()
		result, errTest := runtime.testUpstream(ctx, request.Body, request.Headers)
		if errTest != nil {
			return jsonManagementResponse(http.StatusBadGateway, map[string]any{
				"error":   "upstream_test_failed",
				"message": errTest.Error(),
			})
		}
		return jsonManagementResponse(http.StatusOK, result)
	}

	body, _ := json.Marshal(map[string]any{"error": "not_found", "path": request.Path})
	return okEnvelope(managementResponse{
		StatusCode: http.StatusNotFound,
		Headers:    http.Header{"Content-Type": []string{"application/json; charset=utf-8"}},
		Body:       body,
	})
}

func jsonManagementResponse(statusCode int, value any) ([]byte, error) {
	body, errMarshal := json.Marshal(value)
	if errMarshal != nil {
		return nil, errMarshal
	}
	return okEnvelope(managementResponse{
		StatusCode: statusCode,
		Headers: http.Header{
			"Content-Type":  []string{"application/json; charset=utf-8"},
			"Cache-Control": []string{"no-store"},
		},
		Body: body,
	})
}

func (runtime *pluginRuntime) status() runtimeStatus {
	runtime.mu.RLock()
	cfg := runtime.config
	active := runtime.server != nil
	startedAt := runtime.startedAt
	lastError := runtime.lastError
	lastUpstreamErrorAt := runtime.lastUpstreamErrorAt
	lastUpstreamStatus := runtime.lastUpstreamStatus
	lastUpstreamRequest := runtime.lastUpstreamRequest
	lastUpstreamTrace := runtime.lastUpstreamTrace
	runtime.mu.RUnlock()

	status := runtimeStatus{
		Plugin:                 pluginName,
		Version:                version,
		Active:                 active,
		Listen:                 cfg.Listen,
		LastError:              lastError,
		BootstrapRetries:       configWithDefaults(cfg).BootstrapRetries,
		RetryAttempts:          runtime.stats.retryAttempts.Load(),
		UpstreamStatusErrors:   runtime.stats.upstreamStatusErrors.Load(),
		ThinkingBlocksStripped: runtime.stats.thinkingBlocksStripped.Load(),
		LastUpstreamStatus:     lastUpstreamStatus,
		LastUpstreamRequestID:  lastUpstreamRequest,
		LastUpstreamTraceID:    lastUpstreamTrace,
		Requests:               runtime.stats.requests.Load(),
		UpstreamErrors:         runtime.stats.upstreamErrors.Load(),
		SSEResponses:           runtime.stats.sseResponses.Load(),
		SSELines:               runtime.stats.sseLines.Load(),
		RewrittenLines:         runtime.stats.rewrittenLines.Load(),
		ParseFailures:          runtime.stats.parseFailures.Load(),
		ActiveStreams:          runtime.stats.activeStreams.Load(),
	}
	if cfg.Upstream != nil {
		status.Upstream = cfg.Upstream.Redacted()
	}
	if !startedAt.IsZero() {
		status.StartedAt = startedAt.Format(time.RFC3339)
	}
	if !lastUpstreamErrorAt.IsZero() {
		status.LastUpstreamErrorAt = lastUpstreamErrorAt.Format(time.RFC3339)
	}
	return status
}
