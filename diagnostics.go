package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const maxDiagnosticBodyBytes = 4 << 10

var (
	bearerPattern         = regexp.MustCompile(`(?i)bearer\s+[^\s",}]+`)
	secretPattern         = regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{4,}`)
	quotedKeyValuePattern = regexp.MustCompile(`(?i)("[^"]*(?:authorization|api[_-]?key|token|secret|password)[^"]*"\s*:\s*")[^"]*`)
	plainKeyValuePattern  = regexp.MustCompile(`(?i)((?:authorization|x-api-key|api_key|token|secret|password)\s*[=:]\s*)[^\s,;}]+`)
)

type upstreamDiagnostic struct {
	Status      int
	RetryAfter  string
	RequestID   string
	TraceID     string
	CFRay       string
	ContentType string
}

func upstreamErrorHeaders(response *http.Response) upstreamDiagnostic {
	return upstreamDiagnostic{
		Status:      response.StatusCode,
		RetryAfter:  response.Header.Get("Retry-After"),
		RequestID:   firstHeader(response.Header, "request-id", "x-request-id", "anthropic-request-id", "openai-request-id"),
		TraceID:     firstHeader(response.Header, "trace-id", "x-trace-id"),
		CFRay:       response.Header.Get("CF-Ray"),
		ContentType: response.Header.Get("Content-Type"),
	}
}

type diagnosticReadCloser struct {
	io.Reader
	io.Closer
}

type diagnosticExcerpt []byte

func (excerpt *diagnosticExcerpt) Write(data []byte) (int, error) {
	remaining := maxDiagnosticBodyBytes - len(*excerpt)
	*excerpt = append(*excerpt, data[:min(remaining, len(data))]...)
	return len(data), nil
}

func captureDiagnosticBody(body io.ReadCloser) (io.ReadCloser, *diagnosticExcerpt) {
	excerpt := new(diagnosticExcerpt)
	return &diagnosticReadCloser{Reader: io.TeeReader(body, excerpt), Closer: body}, excerpt
}

func firstHeader(headers http.Header, names ...string) string {
	for _, name := range names {
		if value := strings.TrimSpace(headers.Get(name)); value != "" {
			return value
		}
	}
	return ""
}

func redactDiagnostic(raw []byte) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return ""
	}
	var value any
	if json.Unmarshal(trimmed, &value) == nil {
		redactJSONValue(value)
		if encoded, errMarshal := json.Marshal(value); errMarshal == nil {
			trimmed = encoded
		}
	}
	redacted := bearerPattern.ReplaceAllString(string(trimmed), "Bearer [REDACTED]")
	redacted = secretPattern.ReplaceAllString(redacted, "[REDACTED]")
	redacted = quotedKeyValuePattern.ReplaceAllString(redacted, "${1}[REDACTED]")
	redacted = plainKeyValuePattern.ReplaceAllString(redacted, "${1}[REDACTED]")
	return flattenControlCharacters(redacted)
}

func redactJSONValue(value any) {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			if sensitiveDiagnosticKey(key) {
				typed[key] = "[REDACTED]"
				continue
			}
			redactJSONValue(child)
			if text, ok := typed[key].(string); ok {
				typed[key] = redactInlineSecret(text)
			}
		}
	case []any:
		for index, child := range typed {
			redactJSONValue(child)
			if text, ok := typed[index].(string); ok {
				typed[index] = redactInlineSecret(text)
			}
		}
	}
}

func sensitiveDiagnosticKey(key string) bool {
	normalized := strings.ToLower(strings.NewReplacer("-", "", "_", "", ".", "").Replace(key))
	return normalized == "authorization" || normalized == "xapikey" || normalized == "apikey" ||
		strings.Contains(normalized, "token") || strings.Contains(normalized, "secret") || strings.Contains(normalized, "password")
}

func redactInlineSecret(value string) string {
	value = bearerPattern.ReplaceAllString(value, "Bearer [REDACTED]")
	return secretPattern.ReplaceAllString(value, "[REDACTED]")
}

func flattenControlCharacters(value string) string {
	return strings.Map(func(character rune) rune {
		if character < 0x20 || character == 0x7f {
			return ' '
		}
		return character
	}, value)
}

func parseRetryAfter(value string, now time.Time) (time.Duration, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, false
	}
	if parsed, errParse := time.ParseDuration(value + "s"); errParse == nil && parsed >= 0 {
		return parsed, true
	}
	if parsed, errParse := http.ParseTime(value); errParse == nil {
		delay := parsed.Sub(now)
		if delay < 0 {
			delay = 0
		}
		return delay, true
	}
	return 0, false
}
