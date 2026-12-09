package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (function roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return function(request)
}

func onboardingRuntime(handler roundTripFunc) *pluginRuntime {
	runtime := newPluginRuntime()
	runtime.onboardingHTTPClient = &http.Client{Transport: handler}
	return runtime
}

func jsonResponse(statusCode int, body string) *http.Response {
	return &http.Response{
		StatusCode: statusCode,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func setupPayload(t *testing.T, upstreamURL, model string) []byte {
	t.Helper()
	raw, errMarshal := json.Marshal(upstreamSetupRequest{
		UpstreamURL: upstreamURL,
		APIKey:      "test-secret",
		Model:       model,
	})
	if errMarshal != nil {
		t.Fatal(errMarshal)
	}
	return raw
}

func protocolSetupPayload(t *testing.T, upstreamURL, model, protocol string) []byte {
	t.Helper()
	raw, errMarshal := json.Marshal(upstreamSetupRequest{
		UpstreamURL: upstreamURL,
		APIKey:      "test-secret",
		Model:       model,
		Protocol:    protocol,
	})
	if errMarshal != nil {
		t.Fatal(errMarshal)
	}
	return raw
}

func TestDiscoverModelsUsesAnthropicEndpointAndHeaders(t *testing.T) {
	runtime := onboardingRuntime(func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodGet || request.URL.Path != "/gateway/v1/models" {
			t.Fatalf("unexpected request: %s %s", request.Method, request.URL.Path)
		}
		if request.Header.Get("X-Api-Key") != "test-secret" || request.Header.Get("Anthropic-Version") == "" {
			t.Fatalf("missing Anthropic headers: %#v", request.Header)
		}
		return jsonResponse(http.StatusOK, `{"data":[{"id":"claude-opus-5","display_name":"Claude Opus 5"},{"id":"claude-sonnet-5"}]}`), nil
	})

	result, errDiscover := runtime.discoverModels(context.Background(), setupPayload(t, "https://upstream.example/gateway", ""))
	if errDiscover != nil {
		t.Fatal(errDiscover)
	}
	if len(result.Models) != 2 || result.Models[0].ID != "claude-opus-5" || result.Models[0].DisplayName != "Claude Opus 5" {
		t.Fatalf("unexpected models: %#v", result.Models)
	}
}

func TestTestUpstreamSendsMinimalMessageRequest(t *testing.T) {
	runtime := onboardingRuntime(func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodPost || request.URL.Path != "/v1/messages" {
			t.Fatalf("unexpected request: %s %s", request.Method, request.URL.Path)
		}
		var body struct {
			Model     string `json:"model"`
			MaxTokens int    `json:"max_tokens"`
			Stream    bool   `json:"stream"`
		}
		if errDecode := json.NewDecoder(request.Body).Decode(&body); errDecode != nil {
			t.Fatal(errDecode)
		}
		if body.Model != "claude-opus-5" || body.MaxTokens != 1 || body.Stream {
			t.Fatalf("unexpected body: %#v", body)
		}
		if got := request.UserAgent(); got != defaultClaudeUserAgent {
			t.Fatalf("Claude user agent = %q", got)
		}
		return jsonResponse(http.StatusOK, `{"content":[{"type":"text","text":"OK"}]}`), nil
	})

	result, errTest := runtime.testUpstream(context.Background(), setupPayload(t, "https://upstream.example", "claude-opus-5"), nil)
	if errTest != nil {
		t.Fatal(errTest)
	}
	if !result.OK || result.StatusCode != http.StatusOK {
		t.Fatalf("unexpected result: %#v", result)
	}
}

func TestCodexUpstreamUsesHTTPResponses(t *testing.T) {
	runtime := onboardingRuntime(func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodPost || request.URL.String() != "https://agentrouter.org/v1/responses" {
			t.Fatalf("unexpected request: %s %s", request.Method, request.URL)
		}
		if request.Header.Get("Authorization") != "Bearer test-secret" || request.Header.Get("X-Api-Key") != "" {
			t.Fatalf("unexpected authorization: %#v", request.Header)
		}
		var body struct {
			Model           string              `json:"model"`
			Input           []map[string]string `json:"input"`
			Stream          bool                `json:"stream"`
			MaxOutputTokens int                 `json:"max_output_tokens"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.Model != "gpt-test" || body.Stream || len(body.Input) != 1 || body.Input[0]["role"] != "user" || body.MaxOutputTokens != 128 {
			t.Fatalf("unexpected request body: %#v", body)
		}
		return jsonResponse(http.StatusOK, `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"OK"}]}]}`), nil
	})
	result, err := runtime.testUpstream(context.Background(), protocolSetupPayload(t, "https://agentrouter.org", "gpt-test", "codex"), nil)
	if err != nil || !result.OK || result.BaseURL != "https://agentrouter.org/v1" {
		t.Fatalf("result=%#v err=%v", result, err)
	}
}

func TestUpstreamTestClientHeaders(t *testing.T) {
	for _, test := range []struct {
		name, protocol, configuredUA, configuredOriginator, incomingUA, incomingOriginator, wantUA, wantOriginator string
	}{
		{name: "Codex defaults for browser and placeholders", protocol: "codex", configuredUA: "$User-Agent", configuredOriginator: "$originator", incomingUA: "Mozilla/5.0", wantUA: defaultCodexUserAgent, wantOriginator: defaultCodexOriginator},
		{name: "Codex forwards incoming headers", protocol: "codex", incomingUA: "codex_cli_rs/1.0", incomingOriginator: "codex-client", wantUA: "codex_cli_rs/1.0", wantOriginator: "codex-client"},
		{name: "Codex respects provider headers", protocol: "codex", configuredUA: "configured-agent", configuredOriginator: "configured-originator", incomingUA: "codex_exec/1.0", incomingOriginator: "incoming", wantUA: "configured-agent", wantOriginator: "configured-originator"},
		{name: "Claude forwards matching client UA", protocol: "anthropic", incomingUA: "claude-cli/1.0 (external, cli)", wantUA: "claude-cli/1.0 (external, cli)"},
		{name: "Claude defaults for browser UA", protocol: "anthropic", incomingUA: "Mozilla/5.0", wantUA: defaultClaudeUserAgent},
	} {
		t.Run(test.name, func(t *testing.T) {
			outgoing := make(http.Header)
			setProtocolHeaders(outgoing, "test-secret", test.protocol)
			incoming := make(http.Header)
			incoming.Set("User-Agent", test.incomingUA)
			incoming.Set("originator", test.incomingOriginator)
			setTestClientHeaders(outgoing, upstreamSetupRequest{Protocol: test.protocol, UserAgent: test.configuredUA, Originator: test.configuredOriginator}, incoming)
			if got := outgoing.Get("User-Agent"); got != test.wantUA {
				t.Fatalf("User-Agent = %q, want %q", got, test.wantUA)
			}
			if got := outgoing.Get("originator"); got != test.wantOriginator {
				t.Fatalf("originator = %q, want %q", got, test.wantOriginator)
			}
		})
	}
}

func TestOpenAIProtocolNormalizesV1AndUsesBearer(t *testing.T) {
	requests := 0
	runtime := onboardingRuntime(func(request *http.Request) (*http.Response, error) {
		requests++
		if request.Header.Get("Authorization") != "Bearer test-secret" || request.Header.Get("X-Api-Key") != "" {
			t.Fatalf("unexpected OpenAI headers: %#v", request.Header)
		}
		switch requests {
		case 1:
			if request.Method != http.MethodGet || request.URL.Path != "/gateway/v1/models" {
				t.Fatalf("unexpected discovery request: %s %s", request.Method, request.URL.Path)
			}
			return jsonResponse(http.StatusOK, `{"data":[{"id":"gpt-test"}]}`), nil
		case 2:
			if request.Method != http.MethodPost || request.URL.Path != "/gateway/v1/chat/completions" {
				t.Fatalf("unexpected test request: %s %s", request.Method, request.URL.Path)
			}
			return jsonResponse(http.StatusOK, `{"choices":[{"message":{"content":"OK"}}]}`), nil
		default:
			t.Fatalf("unexpected request count: %d", requests)
			return nil, nil
		}
	})

	discovered, errDiscover := runtime.discoverModels(context.Background(), protocolSetupPayload(t, "https://upstream.example/gateway", "", "openai"))
	if errDiscover != nil {
		t.Fatal(errDiscover)
	}
	if discovered.BaseURL != "https://upstream.example/gateway/v1" {
		t.Fatalf("base URL=%q", discovered.BaseURL)
	}
	tested, errTest := runtime.testUpstream(context.Background(), protocolSetupPayload(t, "https://upstream.example/gateway/v1", "gpt-test", "openai"), nil)
	if errTest != nil {
		t.Fatal(errTest)
	}
	if tested.BaseURL != "https://upstream.example/gateway/v1" {
		t.Fatalf("base URL=%q", tested.BaseURL)
	}
}

func TestAnthropicProtocolRemovesAccidentalV1FromBase(t *testing.T) {
	runtime := onboardingRuntime(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path != "/gateway/v1/models" {
			t.Fatalf("unexpected request path: %s", request.URL.Path)
		}
		return jsonResponse(http.StatusOK, `{"data":[{"id":"claude-test"}]}`), nil
	})
	result, errDiscover := runtime.discoverModels(context.Background(), protocolSetupPayload(t, "https://upstream.example/gateway/v1/", "", "anthropic"))
	if errDiscover != nil {
		t.Fatal(errDiscover)
	}
	if result.BaseURL != "https://upstream.example/gateway" {
		t.Fatalf("base URL=%q", result.BaseURL)
	}
}

func TestDiscoverModelsDoesNotExposeAPIKeyInError(t *testing.T) {
	runtime := onboardingRuntime(func(_ *http.Request) (*http.Response, error) {
		return jsonResponse(http.StatusUnauthorized, `{"error":"rejected test-secret"}`), nil
	})
	_, errDiscover := runtime.discoverModels(context.Background(), setupPayload(t, "https://upstream.example", ""))
	if errDiscover == nil || !strings.Contains(errDiscover.Error(), "HTTP 401") {
		t.Fatalf("error=%v", errDiscover)
	}
	if strings.Contains(errDiscover.Error(), "test-secret") {
		t.Fatalf("API key leaked in error: %v", errDiscover)
	}
}

func TestCodexUpstreamReturnsUpstreamStatusAndMessage(t *testing.T) {
	runtime := onboardingRuntime(func(_ *http.Request) (*http.Response, error) {
		return jsonResponse(http.StatusServiceUnavailable, `{"error":{"message":"当前分组 core 下对于模型 gemini-4-carbon 无可用渠道","type":"new_api_error"}}`), nil
	})
	_, err := runtime.testUpstream(context.Background(), protocolSetupPayload(t, "https://agentrouter.org", "gemini-4-carbon", "codex"), nil)
	const want = "upstream returned HTTP 503: 当前分组 core 下对于模型 gemini-4-carbon 无可用渠道"
	if err == nil || err.Error() != want {
		t.Fatalf("error = %v, want %q", err, want)
	}
}

func TestAgentRouterChatCompletionsProbeUsesCompatibleHeadersAndRequiresText(t *testing.T) {
	runtime := onboardingRuntime(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path != "/v1/chat/completions" || request.UserAgent() != defaultCodexUserAgent || request.Header.Get("originator") != defaultCodexOriginator {
			t.Fatalf("unexpected AgentRouter chat request: %s, UA %q", request.URL, request.UserAgent())
		}
		var body struct {
			MaxTokens int `json:"max_tokens"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil || body.MaxTokens != 128 {
			t.Fatalf("unexpected AgentRouter chat request body: %#v, %v", body, err)
		}
		return jsonResponse(http.StatusOK, `{"choices":[{"message":{"content":""}}]}`), nil
	})
	_, err := runtime.testUpstream(context.Background(), protocolSetupPayload(t, "https://agentrouter.org", "gemini-4-carbon", "openai"), nil)
	if err == nil || !strings.Contains(err.Error(), "did not return a Chat Completions reply") {
		t.Fatalf("empty reply error = %v", err)
	}
}

func TestGeminiProbeUsesGenerateContent(t *testing.T) {
	runtime := onboardingRuntime(func(request *http.Request) (*http.Response, error) {
		if request.URL.String() != "https://agentrouter.org/v1beta/models/gemini-4-neon:generateContent" {
			t.Fatalf("unexpected Gemini URL: %s", request.URL)
		}
		if request.Header.Get("X-Goog-Api-Key") != "test-secret" || request.UserAgent() != defaultCodexUserAgent || request.Header.Get("Authorization") != "" {
			t.Fatalf("unexpected Gemini headers: %#v", request.Header)
		}
		var body struct {
			Contents []struct {
				Parts []struct{ Text string }
			} `json:"contents"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil || len(body.Contents) != 1 || len(body.Contents[0].Parts) != 1 || body.Contents[0].Parts[0].Text == "" {
			t.Fatalf("unexpected Gemini body: %#v, %v", body, err)
		}
		return jsonResponse(http.StatusOK, `{"candidates":[{"content":{"parts":[{"text":"reasoning","thought":true},{"text":"OK"}]}}]}`), nil
	})
	result, err := runtime.testUpstream(context.Background(), protocolSetupPayload(t, "https://agentrouter.org/v1beta/", "models/gemini-4-neon", "gemini"), nil)
	if err != nil || !result.OK || result.BaseURL != "https://agentrouter.org" {
		t.Fatalf("unexpected Gemini result: %#v, %v", result, err)
	}
	if hasGeminiText([]byte(`{"candidates":[{"content":{"parts":[{"text":"reasoning","thought":true}]}}]}`)) {
		t.Fatal("a response containing only reasoning should not pass the Gemini test")
	}
}

func TestParseDiscoveredModelsSupportsModelsShapeAndDeduplicates(t *testing.T) {
	models, errParse := parseDiscoveredModels([]byte(`{"models":[{"name":"claude-a"},{"id":"claude-a"},{"id":"claude-b","name":"Claude B"}]}`))
	if errParse != nil {
		t.Fatal(errParse)
	}
	if len(models) != 2 || models[0].ID != "claude-a" || models[1].DisplayName != "Claude B" {
		t.Fatalf("unexpected models: %#v", models)
	}
}

func TestManagementRegistrationIncludesOnboardingRoutes(t *testing.T) {
	registration := managementRegistration()
	routes := make(map[string]string, len(registration.Routes))
	for _, route := range registration.Routes {
		routes[route.Path] = route.Method
	}
	if routes[managementRoutePrefix+"/discover-models"] != http.MethodPost {
		t.Fatalf("discover route missing: %#v", routes)
	}
	if routes[managementRoutePrefix+"/test-upstream"] != http.MethodPost {
		t.Fatalf("test route missing: %#v", routes)
	}
}

func TestStatusPageContainsSetupFormAndEscapedBootData(t *testing.T) {
	page := statusPage(runtimeStatus{
		Active:    true,
		Listen:    "127.0.0.1:8328",
		Upstream:  "https://agentrouter.org",
		LastError: "</script><script>alert(1)</script>",
	})
	for _, expected := range []string{"setupForm", "discover-models", "test-upstream", "http://127.0.0.1:8328"} {
		if !strings.Contains(page, expected) {
			t.Fatalf("page missing %q", expected)
		}
	}
	if strings.Contains(page, "</script><script>alert(1)</script>") {
		t.Fatal("boot data was not escaped for script context")
	}
}
