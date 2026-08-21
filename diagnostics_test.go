package main

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestInspectUpstreamErrorRedactsAndRestoresBody(t *testing.T) {
	body := `{"authorization":"Bearer top-secret","api_key":"sk-1234567890abcdef","message":"line one\nline two Bearer hidden"}`
	response := &http.Response{
		StatusCode: http.StatusTooManyRequests,
		Header: http.Header{
			"X-Request-Id": []string{"request-123"},
			"X-Trace-Id":   []string{"trace-456"},
			"Retry-After":  []string{"2"},
			"Cf-Ray":       []string{"ray-789"},
		},
		Body: io.NopCloser(strings.NewReader(body)),
	}
	diagnostic := inspectUpstreamError(response)
	if diagnostic.RequestID != "request-123" || diagnostic.TraceID != "trace-456" || diagnostic.RetryAfter != "2" || diagnostic.CFRay != "ray-789" {
		t.Fatalf("diagnostic=%#v", diagnostic)
	}
	if strings.Contains(diagnostic.BodyExcerpt, "top-secret") || strings.Contains(diagnostic.BodyExcerpt, "sk-123") || strings.Contains(diagnostic.BodyExcerpt, "hidden") {
		t.Fatalf("secret was logged: %s", diagnostic.BodyExcerpt)
	}
	if strings.ContainsAny(diagnostic.BodyExcerpt, "\r\n") {
		t.Fatalf("control character was not flattened: %q", diagnostic.BodyExcerpt)
	}
	restored, errRead := io.ReadAll(diagnostic.ResponseBody)
	if errRead != nil || string(restored) != body {
		t.Fatalf("restored=%q err=%v", restored, errRead)
	}
}

func TestParseRetryAfter(t *testing.T) {
	now := time.Date(2026, 8, 21, 12, 0, 0, 0, time.UTC)
	if delay, ok := parseRetryAfter("3", now); !ok || delay != 3*time.Second {
		t.Fatalf("seconds delay=%v ok=%v", delay, ok)
	}
	if delay, ok := parseRetryAfter(now.Add(5*time.Second).Format(http.TimeFormat), now); !ok || delay != 5*time.Second {
		t.Fatalf("date delay=%v ok=%v", delay, ok)
	}
}

func TestRedactDiagnosticHandlesTruncatedJSON(t *testing.T) {
	input := []byte(`{"access_token":"plain-value","nested":{"password":"also-secret"`)
	got := redactDiagnostic(input)
	if strings.Contains(got, "plain-value") || strings.Contains(got, "also-secret") {
		t.Fatalf("truncated JSON leaked a secret: %s", got)
	}
}
