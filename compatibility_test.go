package main

import "testing"

func TestParseLifecycleConfigAcceptsNewerHostSchema(t *testing.T) {
	// CPA v7.2.136 currently sends host schema 3 while this plugin only needs
	// schema 1 capabilities. New additive host schemas must remain compatible.
	payload := lifecyclePayloadWithSchema(t, "enabled: true\n", 3)
	if _, errParse := parseLifecycleConfig(payload); errParse != nil {
		t.Fatalf("newer host schema rejected: %v", errParse)
	}
}
