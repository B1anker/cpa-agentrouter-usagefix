package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestStripHistoricalThinkingRemovesSignedBlocksAndPreservesOrder(t *testing.T) {
	input := []byte(`{"model":"claude","messages":[{"role":"assistant","content":[{"type":"thinking","thinking":"private","signature":"secret-signature"},{"type":"text","text":"visible"},{"type":"tool_use","id":"tool-1","name":"lookup","input":{}}]},{"role":"user","content":"continue"},{"role":"assistant","content":[{"type":"redacted_thinking","data":"opaque"}]}]}`)
	got, stripped := stripHistoricalThinking(input)
	if stripped != 2 {
		t.Fatalf("stripped=%d body=%s", stripped, got)
	}
	if strings.Contains(string(got), "secret-signature") || strings.Contains(string(got), "private") || strings.Contains(string(got), "opaque") {
		t.Fatalf("thinking data remained: %s", got)
	}
	var document struct {
		Messages []struct {
			Role    string `json:"role"`
			Content any    `json:"content"`
		} `json:"messages"`
	}
	if errUnmarshal := json.Unmarshal(got, &document); errUnmarshal != nil {
		t.Fatal(errUnmarshal)
	}
	if len(document.Messages) != 3 || document.Messages[0].Role != "assistant" || document.Messages[1].Role != "user" {
		t.Fatalf("message order changed: %#v", document.Messages)
	}
	first := document.Messages[0].Content.([]any)
	if first[0].(map[string]any)["type"] != "text" || first[1].(map[string]any)["type"] != "tool_use" {
		t.Fatalf("remaining block order changed: %#v", first)
	}
	last := document.Messages[2].Content.([]any)
	if last[0].(map[string]any)["text"] != omittedThinkingText {
		t.Fatalf("thinking-only message is invalid: %#v", last)
	}
}

func TestStripHistoricalThinkingFailsOpen(t *testing.T) {
	for _, input := range [][]byte{
		[]byte(`not-json`),
		[]byte(`{"messages":[{"role":"user","content":"plain text"}]}`),
		[]byte(`{"input":"unrelated"}`),
	} {
		got, stripped := stripHistoricalThinking(input)
		if stripped != 0 || string(got) != string(input) {
			t.Fatalf("input=%s stripped=%d got=%s", input, stripped, got)
		}
	}
}
