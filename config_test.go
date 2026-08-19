package main

import (
	"encoding/json"
	"strings"
	"testing"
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
