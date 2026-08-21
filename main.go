package main

/*
#include <stdint.h>
#include <stdlib.h>

typedef struct {
    void* ptr;
    size_t len;
} cliproxy_buffer;

typedef struct {
    uint32_t abi_version;
    void* host_ctx;
    void* call;
    void* free_buffer;
} cliproxy_host_api;

typedef int (*cliproxy_plugin_call_fn)(char*, uint8_t*, size_t, cliproxy_buffer*);
typedef void (*cliproxy_plugin_free_fn)(void*, size_t);
typedef void (*cliproxy_plugin_shutdown_fn)(void);

typedef struct {
    uint32_t abi_version;
    cliproxy_plugin_call_fn call;
    cliproxy_plugin_free_fn free_buffer;
    cliproxy_plugin_shutdown_fn shutdown;
} cliproxy_plugin_api;

extern int cliproxyPluginCall(char*, uint8_t*, size_t, cliproxy_buffer*);
extern void cliproxyPluginFree(void*, size_t);
extern void cliproxyPluginShutdown(void);
*/
import "C"

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"
	"unsafe"
)

const (
	abiVersion    uint32 = 1
	schemaVersion uint32 = 1
	pluginName           = "agentrouter-usagefix"
)

var (
	version    = "dev"
	commit     = "unknown"
	runtimeApp = newPluginRuntime()
)

type envelope struct {
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *envelopeError  `json:"error,omitempty"`
}

type envelopeError struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable,omitempty"`
}

type registration struct {
	SchemaVersion uint32                   `json:"schema_version"`
	Metadata      metadata                 `json:"metadata"`
	Capabilities  registrationCapabilities `json:"capabilities"`
}

type metadata struct {
	Name             string
	Version          string
	Author           string
	GitHubRepository string
	ConfigFields     []configField
}

type configField struct {
	Name        string
	Type        string
	Description string
}

type registrationCapabilities struct {
	ManagementAPI bool `json:"management_api"`
}

//export cliproxy_plugin_init
func cliproxy_plugin_init(_ *C.cliproxy_host_api, plugin *C.cliproxy_plugin_api) C.int {
	if plugin == nil {
		return 1
	}
	plugin.abi_version = C.uint32_t(abiVersion)
	plugin.call = C.cliproxy_plugin_call_fn(C.cliproxyPluginCall)
	plugin.free_buffer = C.cliproxy_plugin_free_fn(C.cliproxyPluginFree)
	plugin.shutdown = C.cliproxy_plugin_shutdown_fn(C.cliproxyPluginShutdown)
	return 0
}

//export cliproxyPluginCall
func cliproxyPluginCall(method *C.char, request *C.uint8_t, requestLen C.size_t, response *C.cliproxy_buffer) (result C.int) {
	if response != nil {
		response.ptr = nil
		response.len = 0
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			slog.Error("agentrouter-usagefix: recovered plugin panic", "error", recovered)
			writeResponse(response, errorEnvelope("plugin_panic", fmt.Sprint(recovered), false))
			result = 1
		}
	}()
	if method == nil {
		writeResponse(response, errorEnvelope("invalid_method", "method is required", false))
		return 1
	}
	var requestBytes []byte
	if request != nil && requestLen > 0 {
		requestBytes = C.GoBytes(unsafe.Pointer(request), C.int(requestLen))
	}
	raw, errHandle := handleMethod(C.GoString(method), requestBytes)
	if errHandle != nil {
		writeResponse(response, errorEnvelope("plugin_error", errHandle.Error(), false))
		return 1
	}
	writeResponse(response, raw)
	return 0
}

//export cliproxyPluginFree
func cliproxyPluginFree(pointer unsafe.Pointer, _ C.size_t) {
	if pointer != nil {
		C.free(pointer)
	}
}

//export cliproxyPluginShutdown
func cliproxyPluginShutdown() {
	defer func() {
		if recovered := recover(); recovered != nil {
			slog.Error("agentrouter-usagefix: recovered shutdown panic", "error", recovered)
		}
	}()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if errShutdown := runtimeApp.shutdown(shutdownCtx); errShutdown != nil {
		slog.Warn("agentrouter-usagefix: shutdown timed out", "error", errShutdown)
	}
}

func handleMethod(method string, request []byte) ([]byte, error) {
	switch method {
	case "plugin.register", "plugin.reconfigure":
		cfg, errConfig := parseLifecycleConfig(request)
		if errConfig != nil {
			return nil, errConfig
		}
		if errApply := runtimeApp.applyConfig(cfg); errApply != nil {
			return nil, errApply
		}
		return okEnvelope(pluginRegistration())
	case "management.register":
		return okEnvelope(managementRegistration())
	case "management.handle":
		return runtimeApp.handleManagement(request)
	case "plugin.shutdown":
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if errShutdown := runtimeApp.shutdown(shutdownCtx); errShutdown != nil {
			return nil, errShutdown
		}
		return okEnvelope(map[string]any{})
	default:
		return errorEnvelope("unknown_method", "unknown method: "+method, false), nil
	}
}

func pluginRegistration() registration {
	return registration{
		SchemaVersion: schemaVersion,
		Metadata: metadata{
			Name:             pluginName,
			Version:          version,
			Author:           "B1anker",
			GitHubRepository: "https://github.com/B1anker/cpa-agentrouter-usagefix",
			ConfigFields: []configField{
				{Name: "listen", Type: "string", Description: "CPA Claude provider base URL source. Default: 127.0.0.1:8328."},
				{Name: "upstream_url", Type: "string", Description: "AgentRouter upstream root URL. It can also be configured from the plugin setup page."},
				{Name: "response_header_timeout_seconds", Type: "integer", Description: "Maximum response-header wait per upstream attempt. Default: 75."},
				{Name: "first_byte_timeout_seconds", Type: "integer", Description: "Total retry budget before the first downstream response. Default: 110."},
				{Name: "bootstrap_retries", Type: "integer", Description: "Maximum retries before a downstream response begins. Default: 1."},
				{Name: "retry_backoff_ms", Type: "integer", Description: "Base retry backoff in milliseconds. Default: 750."},
			},
		},
		Capabilities: registrationCapabilities{ManagementAPI: true},
	}
}

func okEnvelope(value any) ([]byte, error) {
	raw, errMarshal := json.Marshal(value)
	if errMarshal != nil {
		return nil, errMarshal
	}
	return json.Marshal(envelope{OK: true, Result: raw})
}

func errorEnvelope(code, message string, retryable bool) []byte {
	raw, _ := json.Marshal(envelope{OK: false, Error: &envelopeError{Code: code, Message: message, Retryable: retryable}})
	return raw
}

func writeResponse(response *C.cliproxy_buffer, raw []byte) {
	if response == nil || len(raw) == 0 {
		return
	}
	pointer := C.CBytes(raw)
	if pointer == nil {
		return
	}
	response.ptr = pointer
	response.len = C.size_t(len(raw))
}

func main() {}
