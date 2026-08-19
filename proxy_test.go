package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestProxyRewritesSSEAndPreservesRequestHeaders(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/v1/messages" || request.URL.RawQuery != "beta=1" {
			t.Errorf("unexpected upstream URL: %s", request.URL.String())
		}
		if request.Header.Get("Authorization") != "Bearer test-secret" {
			t.Errorf("authorization was not forwarded")
		}
		if request.UserAgent() != "claude-cli/test" {
			t.Errorf("user-agent=%q", request.UserAgent())
		}
		writer.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(writer, "event: message_start\n")
		_, _ = io.WriteString(writer, "data: {\"type\":\"message_start\",\"usage\":{\"input_tokens\":0,\"output_tokens\":0},\"message\":{\"usage\":{\"input_tokens\":44,\"output_tokens\":0}}}\n\n")
		_, _ = io.WriteString(writer, "event: message_delta\n")
		_, _ = io.WriteString(writer, "data: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":9},\"delta\":{}}\n\n")
	}))
	defer upstream.Close()

	upstreamURL, _ := url.Parse(upstream.URL)
	runtime := newPluginRuntime()
	runtime.config = pluginConfig{Enabled: true, Listen: "127.0.0.1:0", Upstream: upstreamURL}
	runtime.server = &http.Server{}
	request := httptest.NewRequest(http.MethodPost, "http://sidecar/v1/messages?beta=1", strings.NewReader(`{"stream":true}`))
	request.Header.Set("Authorization", "Bearer test-secret")
	request.Header.Set("User-Agent", "claude-cli/test")
	recorder := httptest.NewRecorder()

	runtime.ServeHTTP(recorder, request)
	response := recorder.Result()
	body, _ := io.ReadAll(response.Body)
	text := string(body)
	if strings.Contains(text, `"usage":{"input_tokens":0,"output_tokens":0}`) {
		t.Fatalf("zero top-level usage was preserved: %s", text)
	}
	if !strings.Contains(text, `"input_tokens":44`) || !strings.Contains(text, `"output_tokens":9`) {
		t.Fatalf("nested usage was lost: %s", text)
	}
	if runtime.stats.rewrittenLines.Load() != 2 {
		t.Fatalf("rewritten lines=%d", runtime.stats.rewrittenLines.Load())
	}
}

func TestProxyPassesThroughNonSSE(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(http.StatusTeapot)
		_, _ = io.WriteString(writer, `{"usage":{"input_tokens":0}}`)
	}))
	defer upstream.Close()

	upstreamURL, _ := url.Parse(upstream.URL)
	runtime := newPluginRuntime()
	runtime.config = pluginConfig{Enabled: true, Upstream: upstreamURL}
	runtime.server = &http.Server{}
	recorder := httptest.NewRecorder()
	runtime.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "http://sidecar/test", nil))
	if recorder.Code != http.StatusTeapot || recorder.Body.String() != `{"usage":{"input_tokens":0}}` {
		t.Fatalf("code=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestResolveUpstreamURLKeepsBasePath(t *testing.T) {
	base, _ := url.Parse("https://agentrouter.example/api")
	requestURL, _ := url.Parse("/v1/messages?x=1")
	got := resolveUpstreamURL(base, requestURL)
	if got.String() != "https://agentrouter.example/api/v1/messages?x=1" {
		t.Fatalf("resolved=%s", got)
	}
}
