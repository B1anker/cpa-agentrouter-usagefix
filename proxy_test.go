package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func configuredTestRuntime(upstreamURL *url.URL) *pluginRuntime {
	runtime := newPluginRuntime()
	runtime.config = pluginConfig{
		Enabled:               true,
		Upstream:              upstreamURL,
		ResponseHeaderTimeout: time.Second,
		FirstByteTimeout:      5 * time.Second,
		BootstrapRetries:      1,
		RetryBackoff:          0,
	}
	runtime.server = &http.Server{}
	runtime.jitter = func(delay time.Duration) time.Duration { return delay }
	return runtime
}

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

func TestProxyRetries503ThenReturnsSingleSSEAndReplaysRequest(t *testing.T) {
	var calls atomic.Int32
	var bodies [][]byte
	upstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)
		bodies = append(bodies, body)
		if request.Header.Get("Authorization") != "Bearer test-secret" || request.UserAgent() != "claude-cli/test" {
			t.Errorf("headers were not preserved: %#v", request.Header)
		}
		if calls.Add(1) == 1 {
			writer.Header().Set("Content-Type", "application/json")
			writer.Header().Set("X-Request-ID", "first-failure")
			writer.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(writer, `{"error":"busy"}`)
			return
		}
		writer.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(writer, "data: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":1}}\n\n")
	}))
	defer upstream.Close()

	upstreamURL, _ := url.Parse(upstream.URL)
	runtime := configuredTestRuntime(upstreamURL)
	requestBody := `{"stream":true,"messages":[{"role":"user","content":"hi"}]}`
	request := httptest.NewRequest(http.MethodPost, "http://sidecar/v1/messages", strings.NewReader(requestBody))
	request.Header.Set("Authorization", "Bearer test-secret")
	request.Header.Set("User-Agent", "claude-cli/test")
	recorder := httptest.NewRecorder()
	runtime.ServeHTTP(recorder, request)

	if calls.Load() != 2 || len(bodies) != 2 || !bytes.Equal(bodies[0], bodies[1]) || string(bodies[0]) != requestBody {
		t.Fatalf("calls=%d bodies=%q", calls.Load(), bodies)
	}
	if recorder.Code != http.StatusOK || strings.Count(recorder.Body.String(), "message_delta") != 1 {
		t.Fatalf("code=%d body=%s", recorder.Code, recorder.Body.String())
	}
	if runtime.stats.retryAttempts.Load() != 1 || runtime.stats.upstreamStatusErrors.Load() != 1 {
		t.Fatalf("status=%#v", runtime.status())
	}
}

func TestProxyRetriesTransportEOF(t *testing.T) {
	var calls atomic.Int32
	runtime := configuredTestRuntime(mustURL(t, "http://upstream.invalid"))
	runtime.transport = roundTripFunc(func(_ *http.Request) (*http.Response, error) {
		if calls.Add(1) == 1 {
			return nil, io.EOF
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("ok"))}, nil
	})
	recorder := httptest.NewRecorder()
	runtime.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "http://sidecar/test", strings.NewReader("payload")))
	if calls.Load() != 2 || recorder.Code != http.StatusOK || recorder.Body.String() != "ok" {
		t.Fatalf("calls=%d code=%d body=%q", calls.Load(), recorder.Code, recorder.Body.String())
	}
}

func TestProxyDoesNotRetry400AndPreservesErrorBody(t *testing.T) {
	var calls atomic.Int32
	runtime := configuredTestRuntime(mustURL(t, "http://upstream.invalid"))
	runtime.transport = roundTripFunc(func(_ *http.Request) (*http.Response, error) {
		calls.Add(1)
		return &http.Response{
			StatusCode: http.StatusBadRequest,
			Header:     http.Header{"X-Request-Id": []string{"bad-request-id"}, "X-Trace-Id": []string{"bad-trace-id"}},
			Body:       io.NopCloser(strings.NewReader(`{"error":"invalid"}`)),
		}, nil
	})
	recorder := httptest.NewRecorder()
	runtime.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "http://sidecar/test", nil))
	if calls.Load() != 1 || recorder.Code != http.StatusBadRequest || recorder.Body.String() != `{"error":"invalid"}` {
		t.Fatalf("calls=%d code=%d body=%q", calls.Load(), recorder.Code, recorder.Body.String())
	}
	status := runtime.status()
	if status.LastUpstreamStatus != http.StatusBadRequest || status.LastUpstreamRequestID != "bad-request-id" || status.LastUpstreamTraceID != "bad-trace-id" {
		t.Fatalf("status=%#v", status)
	}
}

func TestProxyHonorsRetryAfter(t *testing.T) {
	var calls atomic.Int32
	var slept time.Duration
	runtime := configuredTestRuntime(mustURL(t, "http://upstream.invalid"))
	runtime.sleep = func(_ context.Context, delay time.Duration) error { slept = delay; return nil }
	runtime.transport = roundTripFunc(func(_ *http.Request) (*http.Response, error) {
		if calls.Add(1) == 1 {
			return &http.Response{StatusCode: http.StatusTooManyRequests, Header: http.Header{"Retry-After": []string{"2"}}, Body: io.NopCloser(strings.NewReader("busy"))}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("ok"))}, nil
	})
	recorder := httptest.NewRecorder()
	runtime.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "http://sidecar/test", nil))
	if calls.Load() != 2 || slept != 2*time.Second || recorder.Body.String() != "ok" {
		t.Fatalf("calls=%d slept=%v body=%q", calls.Load(), slept, recorder.Body.String())
	}
}

func TestProxyRetriesWithoutReadingSlowErrorBody(t *testing.T) {
	var calls atomic.Int32
	runtime := configuredTestRuntime(mustURL(t, "http://upstream.invalid"))
	runtime.sleep = func(context.Context, time.Duration) error { return nil }
	runtime.transport = roundTripFunc(func(_ *http.Request) (*http.Response, error) {
		if calls.Add(1) == 1 {
			return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: unreadErrorBody{t}}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("ok"))}, nil
	})
	recorder := httptest.NewRecorder()
	runtime.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "http://sidecar/test", nil))
	if calls.Load() != 2 || recorder.Code != http.StatusOK || recorder.Body.String() != "ok" {
		t.Fatalf("calls=%d code=%d body=%q", calls.Load(), recorder.Code, recorder.Body.String())
	}
}

type unreadErrorBody struct{ t *testing.T }

func (body unreadErrorBody) Read([]byte) (int, error) {
	body.t.Error("retryable upstream error was read before retry")
	return 0, io.EOF
}

func (unreadErrorBody) Close() error { return nil }

func TestProxyFlushesFinalErrorHeadersBeforeSlowBody(t *testing.T) {
	release := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("X-Request-Id", "slow-error")
		writer.WriteHeader(http.StatusBadRequest)
		writer.(http.Flusher).Flush()
		select {
		case <-release:
			_, _ = io.WriteString(writer, "late body")
		case <-request.Context().Done():
		}
	}))
	defer upstream.Close()
	runtime := configuredTestRuntime(mustURL(t, upstream.URL))
	sidecar := httptest.NewServer(runtime)
	defer sidecar.Close()

	client := &http.Client{Timeout: 2 * time.Second}
	response, err := client.Get(sidecar.URL + "/test")
	close(release)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil || response.StatusCode != http.StatusBadRequest ||
		response.Header.Get("X-Request-Id") != "slow-error" || string(body) != "late body" {
		t.Fatalf("status=%d headers=%v body=%q err=%v", response.StatusCode, response.Header, body, err)
	}
}

func TestProxyClientCancellationDoesNotRetry(t *testing.T) {
	var calls atomic.Int32
	runtime := configuredTestRuntime(mustURL(t, "http://upstream.invalid"))
	runtime.transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		calls.Add(1)
		<-request.Context().Done()
		return nil, request.Context().Err()
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	request := httptest.NewRequest(http.MethodPost, "http://sidecar/test", nil).WithContext(ctx)
	runtime.ServeHTTP(httptest.NewRecorder(), request)
	if calls.Load() != 1 || runtime.stats.retryAttempts.Load() != 0 {
		t.Fatalf("calls=%d retries=%d", calls.Load(), runtime.stats.retryAttempts.Load())
	}
}

type alwaysUnexpectedEOF struct{}

func (alwaysUnexpectedEOF) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func TestProxyDoesNotRetryAfterSSEStarts(t *testing.T) {
	var calls atomic.Int32
	runtime := configuredTestRuntime(mustURL(t, "http://upstream.invalid"))
	runtime.transport = roundTripFunc(func(_ *http.Request) (*http.Response, error) {
		calls.Add(1)
		body := io.MultiReader(strings.NewReader("data: {\"type\":\"message_start\"}\n\n"), alwaysUnexpectedEOF{})
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: io.NopCloser(body)}, nil
	})
	recorder := httptest.NewRecorder()
	runtime.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "http://sidecar/test", nil))
	if calls.Load() != 1 || recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), "message_start") {
		t.Fatalf("calls=%d code=%d body=%q", calls.Load(), recorder.Code, recorder.Body.String())
	}
}

func TestProxyResponseHeaderTimeout(t *testing.T) {
	var calls atomic.Int32
	runtime := configuredTestRuntime(mustURL(t, "http://upstream.invalid"))
	runtime.config.BootstrapRetries = 0
	runtime.config.ResponseHeaderTimeout = 20 * time.Millisecond
	runtime.transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		calls.Add(1)
		<-request.Context().Done()
		return nil, request.Context().Err()
	})
	started := time.Now()
	recorder := httptest.NewRecorder()
	runtime.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "http://sidecar/test", nil))
	if elapsed := time.Since(started); calls.Load() != 1 || recorder.Code != http.StatusBadGateway || elapsed > 200*time.Millisecond {
		t.Fatalf("calls=%d code=%d elapsed=%v", calls.Load(), recorder.Code, elapsed)
	}
}

func TestProxyFirstByteBudgetLimitsSecondAttempt(t *testing.T) {
	var calls atomic.Int32
	runtime := configuredTestRuntime(mustURL(t, "http://upstream.invalid"))
	runtime.config.ResponseHeaderTimeout = 200 * time.Millisecond
	runtime.config.FirstByteTimeout = 40 * time.Millisecond
	runtime.transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if calls.Add(1) == 1 {
			return nil, io.EOF
		}
		<-request.Context().Done()
		return nil, request.Context().Err()
	})
	started := time.Now()
	runtime.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "http://sidecar/test", nil))
	if elapsed := time.Since(started); calls.Load() != 2 || elapsed > 160*time.Millisecond {
		t.Fatalf("calls=%d elapsed=%v", calls.Load(), elapsed)
	}
}

type delayedContextBody struct {
	ctx  context.Context
	done bool
}

func (body *delayedContextBody) Read(destination []byte) (int, error) {
	if body.done {
		return 0, io.EOF
	}
	select {
	case <-time.After(60 * time.Millisecond):
		body.done = true
		return copy(destination, "late body"), nil
	case <-body.ctx.Done():
		return 0, body.ctx.Err()
	}
}

func (body *delayedContextBody) Close() error { return nil }

func TestProxyHeaderTimerDoesNotCancelLongResponseBody(t *testing.T) {
	runtime := configuredTestRuntime(mustURL(t, "http://upstream.invalid"))
	runtime.config.ResponseHeaderTimeout = 20 * time.Millisecond
	runtime.transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: &delayedContextBody{ctx: request.Context()}}, nil
	})
	recorder := httptest.NewRecorder()
	runtime.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "http://sidecar/test", nil))
	if recorder.Code != http.StatusOK || recorder.Body.String() != "late body" {
		t.Fatalf("code=%d body=%q", recorder.Code, recorder.Body.String())
	}
}

func TestProxyStripsThinkingOnlyForMessagesEndpoint(t *testing.T) {
	var forwarded []byte
	runtime := configuredTestRuntime(mustURL(t, "http://upstream.invalid"))
	runtime.config.BootstrapRetries = 0
	runtime.transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		forwarded, _ = io.ReadAll(request.Body)
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("ok"))}, nil
	})
	original := `{"messages":[{"role":"assistant","content":[{"type":"thinking","thinking":"private","signature":"signature-value"},{"type":"text","text":"answer"}]}]}`
	runtime.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "http://sidecar/v1/messages", strings.NewReader(original)))
	if strings.Contains(string(forwarded), "signature-value") || strings.Contains(string(forwarded), "private") || !strings.Contains(string(forwarded), "answer") {
		t.Fatalf("forwarded=%s", forwarded)
	}
	if runtime.stats.thinkingBlocksStripped.Load() != 1 {
		t.Fatalf("stripped=%d", runtime.stats.thinkingBlocksStripped.Load())
	}

	runtime.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "http://sidecar/other", strings.NewReader(original)))
	if string(forwarded) != original {
		t.Fatalf("non-messages body changed: %s", forwarded)
	}
}

func TestProxyRejectsKnownOversizedBody(t *testing.T) {
	runtime := configuredTestRuntime(mustURL(t, "http://upstream.invalid"))
	request := httptest.NewRequest(http.MethodPost, "http://sidecar/test", http.NoBody)
	request.ContentLength = maxRequestBodyBytes + 1
	recorder := httptest.NewRecorder()
	runtime.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("code=%d", recorder.Code)
	}
}

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	parsed, errParse := url.Parse(raw)
	if errParse != nil {
		t.Fatal(errParse)
	}
	return parsed
}

func TestRetryableTransportClassification(t *testing.T) {
	if !isRetryableTransportError(io.EOF) || isRetryableTransportError(errors.New("invalid request")) {
		t.Fatal("unexpected transport error classification")
	}
}
