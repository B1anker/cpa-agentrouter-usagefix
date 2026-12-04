const assert = require("node:assert/strict");
const { readFileSync } = require("node:fs");
const path = require("node:path");
const { test } = require("node:test");
const vm = require("node:vm");

const source = readFileSync(path.join(__dirname, "../../scripts/management-catalog.js"), "utf8");
const { agentRouterCatalogEndpoint, agentRouterResponsesEndpoint, agentRouterGeminiEndpoint, pullAgentRouterCatalog, testAgentRouterCodex, testAgentRouterGemini } = vm.runInNewContext(
  source + "\n({ agentRouterCatalogEndpoint, agentRouterResponsesEndpoint, agentRouterGeminiEndpoint, pullAgentRouterCatalog, testAgentRouterCodex, testAgentRouterGemini })", { URL });

test("only the AgentRouter endpoint is adapted", () => {
  for (const url of ["https://agentrouter.org", "https://agentrouter.org/v1", "https://agentrouter.org/v1/models"]) {
    assert.equal(agentRouterCatalogEndpoint(url), true);
  }
  for (const url of ["https://agentrouter.org.example.com/v1", "http://agentrouter.org", "https://agentrouter.org/v2", "https://agentrouter.org/v1?key=bad"]) {
    assert.equal(agentRouterCatalogEndpoint(url), false);
  }
});

test("the provider editor delegates the AgentRouter Responses test to the plugin", async () => {
  assert.equal(agentRouterResponsesEndpoint("https://agentrouter.org/v1/responses"), true);
  assert.equal(agentRouterResponsesEndpoint("https://other.example.test/v1/responses"), false);
  assert.equal(agentRouterResponsesEndpoint("https://agentrouter.org/v1/chat/completions"), false);
  const connection = {
    apiBase: "https://cpa.example.com/cliproxy/v8/management",
    post: async (url, body) => {
      assert.equal(url, "https://cpa.example.com/cliproxy/v0/management/plugins/agentrouter-usagefix/test-upstream");
      assert.equal(body.upstream_url, "https://agentrouter.org");
      assert.equal(body.api_key, "agentrouter-test-key");
      assert.equal(body.model, "gpt-test");
      assert.equal(body.protocol, "codex");
      assert.equal(body.user_agent, "codex-configured/1.0");
      assert.equal(body.originator, undefined);
      return { ok: true, status_code: 200 };
    },
  };
  const result = await testAgentRouterCodex(connection, {
    Authorization: "Bearer agentrouter-test-key",
    "user-agent": "  codex-configured/1.0  ",
    originator: "$originator",
  }, "gpt-test");
  assert.equal(result.statusCode, 200);
});

test("the editor delegates catalog fetching through its authenticated CPA connection", async () => {
  const data = { models: [{ id: "model-a" }] };
  const connection = {
    apiBase: "https://cpa.example.com/cliproxy/v8/management",
    post: async (url, body) => {
      assert.equal(url, "https://cpa.example.com/cliproxy/v0/management/plugins/agentrouter-usagefix/discover-models");
      assert.equal(body.upstream_url, "https://agentrouter.org");
      assert.equal(body.api_key, "agentrouter-test-key");
      return data;
    },
  };
  assert.equal(await pullAgentRouterCatalog(connection, "agentrouter-test-key", { "User-Agent": "$User-Agent" }), data);
  await assert.rejects(pullAgentRouterCatalog(connection, "$TOKEN$", {}), /API Key/);
});

test("the editor surfaces upstream errors from a successful management HTTP response", async () => {
  const message = "upstream returned HTTP 503: 当前分组 core 下对于模型 gemini-4-carbon 无可用渠道";
  const connection = {
    apiBase: "https://cpa.example.com/v8/management",
    post: async () => ({ error: "upstream_test_failed", message }),
  };
  await assert.rejects(
    testAgentRouterCodex(connection, { Authorization: "Bearer agentrouter-test-key" }, "gemini-4-carbon"),
    { message },
  );
});

test("the Gemini editor delegates native AgentRouter tests with the Gemini key", async () => {
  const model = "gemini-4-neon";
  assert.equal(agentRouterGeminiEndpoint("https://agentrouter.org/v1beta/models/" + model + ":generateContent", model), true);
  assert.equal(agentRouterGeminiEndpoint("https://agentrouter.org/v1beta/models/other:generateContent", model), false);
  const connection = {
    apiBase: "https://cpa.example.com/v8/management",
    post: async (_url, body) => {
      assert.equal(body.protocol, "gemini");
      assert.equal(body.api_key, "agentrouter-test-key");
      assert.equal(body.model, model);
      return { ok: true, status_code: 200 };
    },
  };
  assert.equal((await testAgentRouterGemini(connection, { "x-goog-api-key": "agentrouter-test-key" }, model)).statusCode, 200);
});
