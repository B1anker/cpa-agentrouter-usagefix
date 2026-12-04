package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const healthPath = "/_agentrouter_usagefix/healthz"

type proxyStats struct {
	requests               atomic.Uint64
	upstreamErrors         atomic.Uint64
	retryAttempts          atomic.Uint64
	upstreamStatusErrors   atomic.Uint64
	thinkingBlocksStripped atomic.Uint64
	sseResponses           atomic.Uint64
	sseLines               atomic.Uint64
	rewrittenLines         atomic.Uint64
	parseFailures          atomic.Uint64
	activeStreams          atomic.Int64
}

type pluginRuntime struct {
	mu                   sync.RWMutex
	config               pluginConfig
	server               *http.Server
	listener             net.Listener
	startedAt            time.Time
	lastError            string
	lastUpstreamErrorAt  time.Time
	lastUpstreamStatus   int
	lastUpstreamRequest  string
	lastUpstreamTrace    string
	stats                proxyStats
	transport            http.RoundTripper
	onboardingHTTPClient *http.Client
	sleep                func(context.Context, time.Duration) error
	jitter               func(time.Duration) time.Duration
	now                  func() time.Time
}

func newPluginRuntime() *pluginRuntime {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConns = 100
	transport.MaxIdleConnsPerHost = 20
	transport.IdleConnTimeout = 90 * time.Second
	transport.ResponseHeaderTimeout = 0
	transport.ForceAttemptHTTP2 = true
	return &pluginRuntime{
		transport: transport,
		onboardingHTTPClient: &http.Client{
			Transport: transport,
			Timeout:   upstreamRequestTimeout,
		},
		sleep: waitForRetry,
		jitter: func(delay time.Duration) time.Duration {
			if delay <= 0 {
				return 0
			}
			return delay + time.Duration(rand.Int64N(int64(delay/4)+1))
		},
		now: time.Now,
	}
}

func (runtime *pluginRuntime) applyConfig(cfg pluginConfig) error {
	if !cfg.Enabled {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return runtime.shutdown(shutdownCtx)
	}

	runtime.mu.Lock()
	if runtime.server != nil && runtime.config.Listen == cfg.Listen {
		runtime.config = cfg
		runtime.lastError = ""
		runtime.mu.Unlock()
		return nil
	}
	runtime.mu.Unlock()

	listener, errListen := net.Listen("tcp", cfg.Listen)
	if errListen != nil {
		return fmt.Errorf("listen on %s: %w", cfg.Listen, errListen)
	}
	server := &http.Server{
		Handler:           runtime,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       90 * time.Second,
	}

	runtime.mu.Lock()
	oldServer := runtime.server
	runtime.config = cfg
	runtime.server = server
	runtime.listener = listener
	runtime.startedAt = time.Now().UTC()
	runtime.lastError = ""
	runtime.mu.Unlock()

	go runtime.serve(server, listener)
	if oldServer != nil {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if errShutdown := oldServer.Shutdown(shutdownCtx); errShutdown != nil {
			slog.Warn("agentrouter-usagefix: previous listener shutdown failed", "error", errShutdown)
		}
	}
	slog.Info("agentrouter-usagefix: sidecar listening", "listen", listener.Addr().String(), "upstream", cfg.Upstream.Redacted())
	return nil
}

func (runtime *pluginRuntime) serve(server *http.Server, listener net.Listener) {
	errServe := server.Serve(listener)
	if errServe == nil || errors.Is(errServe, http.ErrServerClosed) {
		return
	}
	runtime.mu.Lock()
	if runtime.server == server {
		runtime.lastError = errServe.Error()
	}
	runtime.mu.Unlock()
	slog.Error("agentrouter-usagefix: sidecar stopped unexpectedly", "error", errServe)
}

func (runtime *pluginRuntime) shutdown(ctx context.Context) error {
	runtime.mu.Lock()
	server := runtime.server
	runtime.server = nil
	runtime.listener = nil
	runtime.mu.Unlock()
	if server == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return server.Shutdown(ctx)
}

func (runtime *pluginRuntime) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	if request.URL.Path == healthPath {
		writer.Header().Set("Content-Type", "application/json; charset=utf-8")
		writer.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(writer, `{"ok":true,"plugin":"agentrouter-usagefix"}`)
		return
	}

	runtime.stats.requests.Add(1)
	cfg, ok := runtime.currentConfig()
	if !ok {
		http.Error(writer, "sidecar is not configured", http.StatusServiceUnavailable)
		return
	}
	cfg = configWithDefaults(cfg)
	body, errReadBody := readReplayableRequestBody(request)
	if errReadBody != nil {
		if errors.Is(errReadBody, errRequestBodyTooLarge) {
			http.Error(writer, "request body too large", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(writer, "failed to read request body", http.StatusBadRequest)
		return
	}
	if request.Method == http.MethodPost && request.URL.Path == "/v1/messages" {
		var stripped uint64
		body, stripped = stripHistoricalThinking(body)
		if stripped > 0 {
			runtime.stats.thinkingBlocksStripped.Add(stripped)
			slog.Info("agentrouter-usagefix: stripped non-portable thinking history", "path", request.URL.Path, "thinking_blocks_stripped", stripped)
		}
	}

	target := resolveUpstreamURL(cfg.Upstream, request.URL)
	startedAt := runtime.now()
	deadline := startedAt.Add(cfg.FirstByteTimeout)
	maxAttempts := cfg.BootstrapRetries + 1
	var response *http.Response
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		remaining := deadline.Sub(runtime.now())
		if remaining <= 0 {
			slog.Warn("agentrouter-usagefix: first-byte budget exhausted", "method", request.Method, "path", request.URL.Path, "attempt", attempt, "max_attempts", maxAttempts, "elapsed", runtime.now().Sub(startedAt))
			http.Error(writer, "upstream request failed", http.StatusBadGateway)
			return
		}
		attemptTimeout := minDuration(cfg.ResponseHeaderTimeout, remaining)
		outbound := newReplayableOutbound(request, target, body)
		var errRoundTrip error
		var attemptTimedOut bool
		response, errRoundTrip, attemptTimedOut = runtime.roundTripAttempt(outbound, attemptTimeout)
		if errRoundTrip != nil {
			runtime.recordTransportError()
			clientCanceled := request.Context().Err() != nil
			retryable := !clientCanceled && (attemptTimedOut || isRetryableTransportError(errRoundTrip))
			delay, willRetry := runtime.retryDelay(cfg, nil, attempt, maxAttempts, deadline, retryable)
			slog.Warn("agentrouter-usagefix: upstream request failed",
				"method", request.Method, "path", request.URL.Path, "attempt", attempt, "max_attempts", maxAttempts,
				"elapsed", runtime.now().Sub(startedAt), "retryable", retryable, "retry_delay", delay, "error", errRoundTrip)
			if clientCanceled {
				return
			}
			if !willRetry || runtime.sleep(request.Context(), delay) != nil {
				http.Error(writer, "upstream request failed", http.StatusBadGateway)
				return
			}
			runtime.stats.retryAttempts.Add(1)
			continue
		}

		if response.StatusCode >= http.StatusBadRequest {
			runtime.stats.upstreamStatusErrors.Add(1)
			diagnostic := upstreamErrorHeaders(response)
			runtime.recordUpstreamStatus(diagnostic)
			retryable := isRetryableStatus(response.StatusCode)
			delay, willRetry := runtime.retryDelay(cfg, response.Header, attempt, maxAttempts, deadline, retryable)
			elapsed := runtime.now().Sub(startedAt)
			if willRetry {
				logUpstreamError(request, diagnostic, "", attempt, maxAttempts, elapsed, delay, retryable)
				_ = response.Body.Close()
				if runtime.sleep(request.Context(), delay) != nil {
					return
				}
				runtime.stats.retryAttempts.Add(1)
				response = nil
				continue
			}
			body, excerpt := captureDiagnosticBody(response.Body)
			response.Body = body
			defer func() {
				logUpstreamError(request, diagnostic, redactDiagnostic(*excerpt), attempt, maxAttempts, elapsed, delay, retryable)
			}()
		}
		break
	}
	if response == nil {
		http.Error(writer, "upstream request failed", http.StatusBadGateway)
		return
	}
	defer func() {
		if errClose := response.Body.Close(); errClose != nil {
			slog.Debug("agentrouter-usagefix: close upstream response", "error", errClose)
		}
	}()

	removeHopByHopHeaders(response.Header)
	copyHeaders(writer.Header(), response.Header)
	isSSE := strings.HasPrefix(strings.ToLower(response.Header.Get("Content-Type")), "text/event-stream")
	if response.Uncompressed || isSSE {
		writer.Header().Del("Content-Encoding")
		writer.Header().Del("Content-Length")
	}
	if isSSE {
		writer.Header().Set("Cache-Control", "no-cache")
		writer.Header().Set("X-Accel-Buffering", "no")
	}
	writer.WriteHeader(response.StatusCode)
	if response.StatusCode >= http.StatusBadRequest {
		// The error body may stall. Give the client the status and headers first.
		_ = http.NewResponseController(writer).Flush()
	}

	if !isSSE {
		if _, errCopy := io.Copy(writer, response.Body); errCopy != nil {
			slog.Debug("agentrouter-usagefix: downstream copy ended", "error", errCopy)
		}
		return
	}

	runtime.stats.sseResponses.Add(1)
	runtime.stats.activeStreams.Add(1)
	defer runtime.stats.activeStreams.Add(-1)
	if errRewrite := runtime.rewriteSSE(writer, response.Body); errRewrite != nil && !errors.Is(errRewrite, context.Canceled) {
		slog.Debug("agentrouter-usagefix: SSE stream ended", "error", errRewrite)
	}
}

func logUpstreamError(request *http.Request, diagnostic upstreamDiagnostic, excerpt string, attempt, maxAttempts int, elapsed, delay time.Duration, retryable bool) {
	slog.Warn("agentrouter-usagefix: upstream returned error",
		"method", request.Method, "path", request.URL.Path, "attempt", attempt, "max_attempts", maxAttempts,
		"elapsed", elapsed, "status", diagnostic.Status, "retryable", retryable,
		"retry_delay", delay, "retry_after", diagnostic.RetryAfter, "request_id", diagnostic.RequestID,
		"trace_id", diagnostic.TraceID, "cf_ray", diagnostic.CFRay, "content_type", diagnostic.ContentType,
		"body_excerpt", excerpt)
}

var errRequestBodyTooLarge = errors.New("request body exceeds limit")

func readReplayableRequestBody(request *http.Request) ([]byte, error) {
	if request.Body == nil {
		return nil, nil
	}
	if request.ContentLength > maxRequestBodyBytes {
		return nil, errRequestBodyTooLarge
	}
	body, errRead := io.ReadAll(io.LimitReader(request.Body, maxRequestBodyBytes+1))
	if errRead != nil {
		return nil, errRead
	}
	if int64(len(body)) > maxRequestBodyBytes {
		return nil, errRequestBodyTooLarge
	}
	return body, nil
}

func newReplayableOutbound(request *http.Request, target *url.URL, body []byte) *http.Request {
	outbound := request.Clone(request.Context())
	outbound.URL = target
	outbound.RequestURI = ""
	outbound.Host = target.Host
	outbound.Body = http.NoBody
	outbound.GetBody = func() (io.ReadCloser, error) {
		return http.NoBody, nil
	}
	outbound.ContentLength = int64(len(body))
	if len(body) > 0 {
		outbound.Body = io.NopCloser(bytes.NewReader(body))
		outbound.GetBody = func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(body)), nil
		}
	}
	removeHopByHopHeaders(outbound.Header)
	outbound.Header.Set("Accept-Encoding", "identity")
	return outbound
}

type cancelOnCloseBody struct {
	io.ReadCloser
	cancel context.CancelFunc
	once   sync.Once
}

func (body *cancelOnCloseBody) Close() error {
	errClose := body.ReadCloser.Close()
	body.once.Do(body.cancel)
	return errClose
}

func (runtime *pluginRuntime) roundTripAttempt(request *http.Request, timeout time.Duration) (*http.Response, error, bool) {
	attemptContext, cancel := context.WithCancel(request.Context())
	outbound := request.Clone(attemptContext)
	var timedOut atomic.Bool
	timerDone := make(chan struct{})
	timer := time.AfterFunc(timeout, func() {
		timedOut.Store(true)
		cancel()
		close(timerDone)
	})
	response, errRoundTrip := runtime.transport.RoundTrip(outbound)
	if !timer.Stop() {
		<-timerDone
	}
	if errRoundTrip != nil {
		if response != nil && response.Body != nil {
			_ = response.Body.Close()
		}
		cancel()
		return nil, errRoundTrip, timedOut.Load()
	}
	if response.Body == nil {
		response.Body = io.NopCloser(strings.NewReader(""))
	}
	response.Body = &cancelOnCloseBody{ReadCloser: response.Body, cancel: cancel}
	return response, nil, false
}

func (runtime *pluginRuntime) retryDelay(cfg pluginConfig, headers http.Header, attempt, maxAttempts int, deadline time.Time, retryable bool) (time.Duration, bool) {
	if !retryable || attempt >= maxAttempts || runtime.now().After(deadline) {
		return 0, false
	}
	delay := cfg.RetryBackoff
	if attempt > 1 {
		delay *= time.Duration(1 << (attempt - 1))
	}
	if headers != nil {
		if retryAfter, ok := parseRetryAfter(headers.Get("Retry-After"), runtime.now()); ok {
			delay = retryAfter
		} else {
			delay = runtime.jitter(delay)
		}
	} else {
		delay = runtime.jitter(delay)
	}
	if delay >= deadline.Sub(runtime.now()) {
		return delay, false
	}
	return delay, true
}

func waitForRetry(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func isRetryableStatus(status int) bool {
	return status == http.StatusTooManyRequests || status == http.StatusInternalServerError ||
		status == http.StatusBadGateway || status == http.StatusServiceUnavailable || status == http.StatusGatewayTimeout
}

func isRetryableTransportError(err error) bool {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	var networkError net.Error
	if errors.As(err, &networkError) {
		return true
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "connection reset") || strings.Contains(message, "timeout awaiting response headers")
}

func minDuration(left, right time.Duration) time.Duration {
	if left < right {
		return left
	}
	return right
}

func configWithDefaults(cfg pluginConfig) pluginConfig {
	if cfg.ResponseHeaderTimeout <= 0 {
		cfg.ResponseHeaderTimeout = defaultResponseHeaderTimeout
	}
	if cfg.FirstByteTimeout <= 0 {
		cfg.FirstByteTimeout = defaultFirstByteTimeout
	}
	if cfg.RetryBackoff < 0 {
		cfg.RetryBackoff = defaultRetryBackoff
	}
	return cfg
}

func (runtime *pluginRuntime) recordTransportError() {
	runtime.stats.upstreamErrors.Add(1)
	runtime.mu.Lock()
	runtime.lastUpstreamErrorAt = runtime.now().UTC()
	runtime.lastUpstreamStatus = 0
	runtime.lastUpstreamRequest = ""
	runtime.lastUpstreamTrace = ""
	runtime.mu.Unlock()
}

func (runtime *pluginRuntime) recordUpstreamStatus(diagnostic upstreamDiagnostic) {
	runtime.mu.Lock()
	runtime.lastUpstreamErrorAt = runtime.now().UTC()
	runtime.lastUpstreamStatus = diagnostic.Status
	runtime.lastUpstreamRequest = diagnostic.RequestID
	runtime.lastUpstreamTrace = diagnostic.TraceID
	runtime.mu.Unlock()
}

func (runtime *pluginRuntime) rewriteSSE(writer http.ResponseWriter, source io.Reader) error {
	reader := bufio.NewReaderSize(source, 64*1024)
	controller := http.NewResponseController(writer)
	rewriter := new(streamRewriter)
	for {
		line, errRead := reader.ReadBytes('\n')
		if len(line) > 0 {
			runtime.stats.sseLines.Add(1)
			rewritten, changed, parseFailed := rewriter.rewriteLine(line)
			if changed {
				runtime.stats.rewrittenLines.Add(1)
			}
			if parseFailed {
				runtime.stats.parseFailures.Add(1)
			}
			if _, errWrite := writer.Write(rewritten); errWrite != nil {
				return errWrite
			}
			if errFlush := controller.Flush(); errFlush != nil {
				return errFlush
			}
		}
		if errRead != nil {
			if errors.Is(errRead, io.EOF) {
				return nil
			}
			return errRead
		}
	}
}

func (runtime *pluginRuntime) currentConfig() (pluginConfig, bool) {
	runtime.mu.RLock()
	defer runtime.mu.RUnlock()
	return runtime.config, runtime.server != nil && runtime.config.Enabled
}

func resolveUpstreamURL(base *url.URL, requestURL *url.URL) *url.URL {
	target := *base
	target.Path = joinURLPath(base.Path, requestURL.Path)
	target.RawPath = ""
	target.RawQuery = requestURL.RawQuery
	return &target
}

func joinURLPath(left, right string) string {
	leftSlash := strings.HasSuffix(left, "/")
	rightSlash := strings.HasPrefix(right, "/")
	switch {
	case leftSlash && rightSlash:
		return left + right[1:]
	case !leftSlash && !rightSlash:
		return left + "/" + right
	default:
		return left + right
	}
}

func copyHeaders(destination, source http.Header) {
	for name, values := range source {
		for _, value := range values {
			destination.Add(name, value)
		}
	}
}

func removeHopByHopHeaders(headers http.Header) {
	if connection := headers.Get("Connection"); connection != "" {
		for _, name := range strings.Split(connection, ",") {
			headers.Del(strings.TrimSpace(name))
		}
	}
	for _, name := range []string{
		"Connection", "Proxy-Connection", "Keep-Alive", "Proxy-Authenticate",
		"Proxy-Authorization", "Te", "Trailer", "Transfer-Encoding", "Upgrade",
	} {
		headers.Del(name)
	}
}
