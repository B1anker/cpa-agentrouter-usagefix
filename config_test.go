package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func lifecyclePayload(t *testing.T, yamlText string) []byte {
	return lifecyclePayloadWithSchema(t, yamlText, schemaVersion)
}

func lifecyclePayloadWithSchema(t *testing.T, yamlText string, hostSchema uint32) []byte {
	t.Helper()
	raw, errMarshal := json.Marshal(lifecycleRequest{ConfigYAML: []byte(yamlText), SchemaVersion: hostSchema})
	if errMarshal != nil {
		t.Fatal(errMarshal)
	}
	return raw
}

func TestParseLifecycleConfigDefaults(t *testing.T) {
	cfg, errParse := parseLifecycleConfig(lifecyclePayload(t, "enabled: true\n"))
	if errParse != nil {
		t.Fatal(errParse)
	}
	if !cfg.Enabled || cfg.Listen != defaultListenURL || cfg.Upstream.String() != defaultUpstream {
		t.Fatalf("unexpected config: %#v", cfg)
	}
	if cfg.ResponseHeaderTimeout != 75*time.Second || cfg.FirstByteTimeout != 110*time.Second || cfg.BootstrapRetries != 1 || cfg.RetryBackoff != 750*time.Millisecond {
		t.Fatalf("unexpected retry defaults: %#v", cfg)
	}
}

func TestParseLifecycleConfigAcceptsRetrySettings(t *testing.T) {
	cfg, errParse := parseLifecycleConfig(lifecyclePayload(t, "response_header_timeout_seconds: 80\nfirst_byte_timeout_seconds: 120\nbootstrap_retries: 2\nretry_backoff_ms: 500\n"))
	if errParse != nil {
		t.Fatal(errParse)
	}
	if cfg.ResponseHeaderTimeout != 80*time.Second || cfg.FirstByteTimeout != 120*time.Second || cfg.BootstrapRetries != 2 || cfg.RetryBackoff != 500*time.Millisecond {
		t.Fatalf("unexpected config: %#v", cfg)
	}
}

func TestParseLifecycleConfigRejectsInvalidRetrySettings(t *testing.T) {
	for _, yamlText := range []string{
		"response_header_timeout_seconds: 0\n",
		"response_header_timeout_seconds: 80\nfirst_byte_timeout_seconds: 79\n",
		"bootstrap_retries: 4\n",
		"retry_backoff_ms: -1\n",
	} {
		if _, errParse := parseLifecycleConfig(lifecyclePayload(t, yamlText)); errParse == nil {
			t.Fatalf("expected error for %q", yamlText)
		}
	}
}

func TestParseLifecycleConfigRejectsPublicListener(t *testing.T) {
	_, errParse := parseLifecycleConfig(lifecyclePayload(t, "enabled: true\nlisten: 0.0.0.0:8328\n"))
	if errParse == nil || !strings.Contains(errParse.Error(), "loopback") {
		t.Fatalf("error=%v", errParse)
	}
}

func TestParseLifecycleConfigAcceptsCustomUpstream(t *testing.T) {
	cfg, errParse := parseLifecycleConfig(lifecyclePayload(t, "listen: '[::1]:8328'\nupstream_url: http://127.0.0.1:9000/base\n"))
	if errParse != nil {
		t.Fatal(errParse)
	}
	if cfg.Upstream.String() != "http://127.0.0.1:9000/base" {
		t.Fatalf("upstream=%s", cfg.Upstream)
	}
}
