package main

import (
	"encoding/json"
	"html"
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
	Plugin         string `json:"plugin"`
	Version        string `json:"version"`
	Active         bool   `json:"active"`
	Listen         string `json:"listen,omitempty"`
	Upstream       string `json:"upstream,omitempty"`
	StartedAt      string `json:"started_at,omitempty"`
	LastError      string `json:"last_error,omitempty"`
	Requests       uint64 `json:"requests"`
	UpstreamErrors uint64 `json:"upstream_errors"`
	SSEResponses   uint64 `json:"sse_responses"`
	SSELines       uint64 `json:"sse_lines"`
	RewrittenLines uint64 `json:"rewritten_lines"`
	ParseFailures  uint64 `json:"parse_failures"`
	ActiveStreams  int64  `json:"active_streams"`
}

func managementRegistration() managementRegistrationResponse {
	return managementRegistrationResponse{
		Routes: []managementRoute{{
			Method:      http.MethodGet,
			Path:        managementRoutePrefix + "/status",
			Description: "Return the embedded AgentRouter SSE sidecar status and rewrite counters.",
		}},
		Resources: []resourceRoute{{
			Path:        "/status",
			Menu:        "AgentRouter Usage Fix",
			Description: "View the embedded SSE sidecar health and rewrite counters.",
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
				Headers:    http.Header{"Content-Type": []string{"text/html; charset=utf-8"}},
				Body:       []byte(statusPage(status)),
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

	body, _ := json.Marshal(map[string]any{"error": "not_found", "path": request.Path})
	return okEnvelope(managementResponse{
		StatusCode: http.StatusNotFound,
		Headers:    http.Header{"Content-Type": []string{"application/json; charset=utf-8"}},
		Body:       body,
	})
}

func (runtime *pluginRuntime) status() runtimeStatus {
	runtime.mu.RLock()
	cfg := runtime.config
	active := runtime.server != nil
	startedAt := runtime.startedAt
	lastError := runtime.lastError
	runtime.mu.RUnlock()

	status := runtimeStatus{
		Plugin:         pluginName,
		Version:        version,
		Active:         active,
		Listen:         cfg.Listen,
		LastError:      lastError,
		Requests:       runtime.stats.requests.Load(),
		UpstreamErrors: runtime.stats.upstreamErrors.Load(),
		SSEResponses:   runtime.stats.sseResponses.Load(),
		SSELines:       runtime.stats.sseLines.Load(),
		RewrittenLines: runtime.stats.rewrittenLines.Load(),
		ParseFailures:  runtime.stats.parseFailures.Load(),
		ActiveStreams:  runtime.stats.activeStreams.Load(),
	}
	if cfg.Upstream != nil {
		status.Upstream = cfg.Upstream.Redacted()
	}
	if !startedAt.IsZero() {
		status.StartedAt = startedAt.Format(time.RFC3339)
	}
	return status
}

func statusPage(status runtimeStatus) string {
	encoded, _ := json.MarshalIndent(status, "", "  ")
	return `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>AgentRouter Usage Fix</title><style>body{font:15px/1.5 system-ui;max-width:900px;margin:40px auto;padding:0 20px}pre{padding:18px;border-radius:12px;background:#111;color:#eee;overflow:auto}h1{margin-bottom:4px}.muted{color:#667085}</style></head><body><h1>AgentRouter Usage Fix</h1><p class="muted">Embedded CPA SSE sidecar status</p><pre>` + html.EscapeString(string(encoded)) + `</pre></body></html>`
}
