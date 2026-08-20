package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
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
	requests       atomic.Uint64
	upstreamErrors atomic.Uint64
	sseResponses   atomic.Uint64
	sseLines       atomic.Uint64
	rewrittenLines atomic.Uint64
	parseFailures  atomic.Uint64
	activeStreams  atomic.Int64
}

type pluginRuntime struct {
	mu                   sync.RWMutex
	config               pluginConfig
	server               *http.Server
	listener             net.Listener
	startedAt            time.Time
	lastError            string
	stats                proxyStats
	transport            *http.Transport
	onboardingHTTPClient *http.Client
}

func newPluginRuntime() *pluginRuntime {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConns = 100
	transport.MaxIdleConnsPerHost = 20
	transport.IdleConnTimeout = 90 * time.Second
	transport.ResponseHeaderTimeout = 60 * time.Second
	transport.ForceAttemptHTTP2 = true
	return &pluginRuntime{
		transport: transport,
		onboardingHTTPClient: &http.Client{
			Transport: transport,
			Timeout:   upstreamRequestTimeout,
		},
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

	target := resolveUpstreamURL(cfg.Upstream, request.URL)
	outbound := request.Clone(request.Context())
	outbound.URL = target
	outbound.RequestURI = ""
	outbound.Host = target.Host
	removeHopByHopHeaders(outbound.Header)
	outbound.Header.Set("Accept-Encoding", "identity")

	response, errRoundTrip := runtime.transport.RoundTrip(outbound)
	if errRoundTrip != nil {
		runtime.stats.upstreamErrors.Add(1)
		slog.Warn("agentrouter-usagefix: upstream request failed", "method", request.Method, "path", request.URL.Path, "error", errRoundTrip)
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
