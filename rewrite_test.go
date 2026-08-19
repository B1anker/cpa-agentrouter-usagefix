package main

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestRewriteSSELineRemovesTopLevelZeroUsage(t *testing.T) {
	input := []byte("data: {\"type\":\"message_start\",\"usage\":{\"input_tokens\":0,\"output_tokens\":0},\"message\":{\"usage\":{\"input_tokens\":123,\"output_tokens\":0}}}\r\n")
	got, changed, failed := rewriteSSELine(input)
	if !changed || failed {
		t.Fatalf("changed=%v failed=%v", changed, failed)
	}
	payload := bytes.TrimSpace(bytes.TrimPrefix(bytes.TrimSpace(got), []byte("data:")))
	var event map[string]any
	if errUnmarshal := json.Unmarshal(payload, &event); errUnmarshal != nil {
		t.Fatal(errUnmarshal)
	}
	if _, exists := event["usage"]; exists {
		t.Fatal("top-level usage was not removed")
	}
	message := event["message"].(map[string]any)
	usage := message["usage"].(map[string]any)
	if usage["input_tokens"].(float64) != 123 {
		t.Fatalf("nested usage changed: %#v", usage)
	}
	if !bytes.HasSuffix(got, []byte("\r\n")) {
		t.Fatalf("CRLF ending was not preserved: %q", got)
	}
}

func TestRewriteSSELineKeepsNonZeroTopLevelUsage(t *testing.T) {
	input := []byte("data: {\"usage\":{\"input_tokens\":12,\"output_tokens\":3}}\n")
	got, changed, failed := rewriteSSELine(input)
	if changed || failed || !bytes.Equal(got, input) {
		t.Fatalf("got=%q changed=%v failed=%v", got, changed, failed)
	}
}

func TestRewriteSSELineKeepsAnthropicCacheUsage(t *testing.T) {
	input := []byte("data: {\"usage\":{\"input_tokens\":0,\"output_tokens\":0,\"cache_read_input_tokens\":25}}\n")
	got, changed, failed := rewriteSSELine(input)
	if changed || failed || !bytes.Equal(got, input) {
		t.Fatalf("got=%q changed=%v failed=%v", got, changed, failed)
	}
}

func TestStreamRewriterMergesStartAndDeltaUsage(t *testing.T) {
	rewriter := new(streamRewriter)
	start := []byte("data: {\"type\":\"message_start\",\"usage\":{\"input_tokens\":0,\"output_tokens\":0},\"message\":{\"usage\":{\"input_tokens\":123,\"cache_read_input_tokens\":100,\"output_tokens\":0}}}\n")
	if _, changed, failed := rewriter.rewriteLine(start); !changed || failed {
		t.Fatalf("start changed=%v failed=%v", changed, failed)
	}
	delta := []byte("data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":17}}\n")
	got, changed, failed := rewriter.rewriteLine(delta)
	if !changed || failed {
		t.Fatalf("delta changed=%v failed=%v", changed, failed)
	}
	payload := bytes.TrimSpace(bytes.TrimPrefix(bytes.TrimSpace(got), []byte("data:")))
	var event map[string]any
	if errUnmarshal := json.Unmarshal(payload, &event); errUnmarshal != nil {
		t.Fatal(errUnmarshal)
	}
	usage := event["usage"].(map[string]any)
	if usage["input_tokens"].(float64) != 123 || usage["output_tokens"].(float64) != 17 || usage["cache_read_input_tokens"].(float64) != 100 {
		t.Fatalf("merged usage=%#v", usage)
	}
}

func TestRewriteSSELineFailsOpen(t *testing.T) {
	input := []byte("data: not-json\n")
	got, changed, failed := rewriteSSELine(input)
	if changed || !failed || !bytes.Equal(got, input) {
		t.Fatalf("got=%q changed=%v failed=%v", got, changed, failed)
	}
}

func TestRewriteSSELineIgnoresDoneAndComments(t *testing.T) {
	for _, input := range [][]byte{[]byte("data: [DONE]\n"), []byte(": ping\n"), []byte("event: message_delta\n")} {
		got, changed, failed := rewriteSSELine(input)
		if changed || failed || !bytes.Equal(got, input) {
			t.Fatalf("input=%q got=%q changed=%v failed=%v", input, got, changed, failed)
		}
	}
}
