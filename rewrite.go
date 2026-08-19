package main

import (
	"bytes"
	"encoding/json"
	"math"
)

var tokenUsageFields = map[string]struct{}{
	"input_tokens":                {},
	"output_tokens":               {},
	"prompt_tokens":               {},
	"completion_tokens":           {},
	"total_tokens":                {},
	"reasoning_tokens":            {},
	"cached_tokens":               {},
	"cache_read_tokens":           {},
	"cache_creation_tokens":       {},
	"cache_read_input_tokens":     {},
	"cache_creation_input_tokens": {},
}

type streamRewriter struct {
	messageStartUsage map[string]any
}

func rewriteSSELine(line []byte) (rewritten []byte, changed bool, parseFailed bool) {
	return new(streamRewriter).rewriteLine(line)
}

func (rewriter *streamRewriter) rewriteLine(line []byte) (rewritten []byte, changed bool, parseFailed bool) {
	ending := []byte(nil)
	body := line
	switch {
	case bytes.HasSuffix(body, []byte("\r\n")):
		ending = []byte("\r\n")
		body = body[:len(body)-2]
	case bytes.HasSuffix(body, []byte("\n")):
		ending = []byte("\n")
		body = body[:len(body)-1]
	}

	if !bytes.HasPrefix(body, []byte("data:")) {
		return line, false, false
	}
	payload := bytes.TrimSpace(body[len("data:"):])
	if len(payload) == 0 || bytes.Equal(payload, []byte("[DONE]")) {
		return line, false, false
	}

	var event map[string]any
	if errUnmarshal := json.Unmarshal(payload, &event); errUnmarshal != nil {
		return line, false, true
	}
	eventType, _ := event["type"].(string)
	if eventType == "message_start" {
		if message, ok := event["message"].(map[string]any); ok {
			if nestedUsage, ok := message["usage"].(map[string]any); ok {
				rewriter.messageStartUsage = cloneUsage(nestedUsage)
			}
		}
	}

	topUsage, hasTopUsage := event["usage"].(map[string]any)
	if hasTopUsage && isZeroTokenUsage(topUsage) {
		delete(event, "usage")
		changed = true
		hasTopUsage = false
	}

	// CPA v7.2.136 publishes the first top-level Claude usage object only.
	// Anthropic splits input/cache usage into message_start and output usage into
	// message_delta, so expose one complete usage object on the final delta.
	if eventType == "message_delta" && hasTopUsage && hasNonZeroTokenUsage(topUsage) && len(rewriter.messageStartUsage) > 0 {
		merged := cloneUsage(rewriter.messageStartUsage)
		for name, value := range topUsage {
			merged[name] = value
		}
		event["usage"] = merged
		changed = true
	}

	if !changed {
		return line, false, false
	}
	encoded, errMarshal := json.Marshal(event)
	if errMarshal != nil {
		return line, false, true
	}
	out := make([]byte, 0, len(encoded)+len(ending)+6)
	out = append(out, "data: "...)
	out = append(out, encoded...)
	out = append(out, ending...)
	return out, true, false
}

func cloneUsage(source map[string]any) map[string]any {
	cloned := make(map[string]any, len(source))
	for name, value := range source {
		cloned[name] = value
	}
	return cloned
}

func hasNonZeroTokenUsage(usage map[string]any) bool {
	for name, value := range usage {
		if _, tracked := tokenUsageFields[name]; !tracked {
			continue
		}
		if number, ok := value.(float64); ok && number != 0 {
			return true
		}
	}
	return false
}

func isZeroTokenUsage(usage map[string]any) bool {
	foundTokenField := false
	for name, value := range usage {
		number, ok := value.(float64)
		if !ok {
			continue
		}
		if math.IsNaN(number) || math.IsInf(number, 0) || number != 0 {
			return false
		}
		if _, tracked := tokenUsageFields[name]; tracked {
			foundTokenField = true
		}
	}
	return foundTokenField
}
