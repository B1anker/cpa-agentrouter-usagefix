package main

import (
	"bytes"
	"encoding/json"
)

const omittedThinkingText = "[previous assistant reasoning omitted because its signature is not portable across upstream routes]"

// stripHistoricalThinking removes signed reasoning blocks that cannot be
// replayed safely when AgentRouter selects a different upstream route.
func stripHistoricalThinking(body []byte) ([]byte, uint64) {
	var document map[string]json.RawMessage
	if json.Unmarshal(body, &document) != nil {
		return body, 0
	}
	messageRaw, exists := document["messages"]
	if !exists {
		return body, 0
	}
	var messages []json.RawMessage
	if json.Unmarshal(messageRaw, &messages) != nil {
		return body, 0
	}

	var stripped uint64
	for index, rawMessage := range messages {
		var message map[string]json.RawMessage
		if json.Unmarshal(rawMessage, &message) != nil {
			continue
		}
		contentRaw, existsContent := message["content"]
		if !existsContent {
			continue
		}
		var blocks []json.RawMessage
		if json.Unmarshal(contentRaw, &blocks) != nil {
			continue
		}
		kept := make([]json.RawMessage, 0, len(blocks))
		for _, rawBlock := range blocks {
			var block struct {
				Type string `json:"type"`
			}
			if json.Unmarshal(rawBlock, &block) == nil && (block.Type == "thinking" || block.Type == "redacted_thinking") {
				stripped++
				continue
			}
			kept = append(kept, rawBlock)
		}
		if len(kept) == len(blocks) {
			continue
		}
		if len(kept) == 0 {
			placeholder, _ := json.Marshal(map[string]string{"type": "text", "text": omittedThinkingText})
			kept = append(kept, placeholder)
		}
		encodedContent, errMarshal := json.Marshal(kept)
		if errMarshal != nil {
			return body, 0
		}
		message["content"] = encodedContent
		encodedMessage, errMarshal := json.Marshal(message)
		if errMarshal != nil {
			return body, 0
		}
		messages[index] = encodedMessage
	}
	if stripped == 0 {
		return body, 0
	}
	encodedMessages, errMarshal := json.Marshal(messages)
	if errMarshal != nil {
		return body, 0
	}
	document["messages"] = encodedMessages
	encoded, errMarshal := json.Marshal(document)
	if errMarshal != nil {
		return body, 0
	}
	return bytes.Clone(encoded), stripped
}
