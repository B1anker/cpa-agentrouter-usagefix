function agentRouterEndpoint(base, paths) {
  try {
    const url = new URL(base);
    return url.origin === "https://agentrouter.org" && !url.username && !url.password
      && !url.search && !url.hash && paths.includes(url.pathname);
  } catch {
    return false;
  }
}

function agentRouterCatalogEndpoint(base) {
  return agentRouterEndpoint(base, ["/", "/v1", "/v1/", "/v1/models", "/v1/models/"]);
}

function agentRouterResponsesEndpoint(base) {
  return agentRouterEndpoint(base, ["/v1/responses"]);
}

function agentRouterGeminiEndpoint(endpoint, model) {
  return agentRouterEndpoint(endpoint, ["/v1beta/models/" + encodeURIComponent(model) + ":generateContent"]);
}

function agentRouterAPIKey(key, headers) {
  return [key, ...Object.entries(headers || {}).flatMap(([name, value]) => {
    switch (name.toLowerCase()) {
      case "x-api-key":
      case "x-goog-api-key": return [value];
      case "authorization": return [typeof value === "string" ? value.match(/^Bearer\s+(.+)$/i)?.[1] : undefined];
      default: return [];
    }
  })].find((value) => typeof value === "string" && value.trim()
    && !value.trim().startsWith("$") && !/\*{4}|\.\.\.|…/.test(value))?.trim();
}

function agentRouterPluginURL(connection, route) {
  const base = new URL(connection.apiBase);
  const managementPath = /\/v8\/management\/?$/;
  if (!managementPath.test(base.pathname)) throw new Error("无法识别当前 CPA 的管理接口地址。");
  base.pathname = base.pathname.replace(managementPath, "") + "/v0/management/plugins/agentrouter-usagefix/" + route;
  base.search = "";
  base.hash = "";

  return base.href;
}

async function pullAgentRouterCatalog(connection, key, headers) {
  const apiKey = agentRouterAPIKey(key, headers);
  if (!apiKey) throw new Error("请输入当前 AgentRouter 提供商的 API Key 后再从端点拉取。");
  return connection.post(agentRouterPluginURL(connection, "discover-models"), {
    upstream_url: "https://agentrouter.org", api_key: apiKey,
  });
}

async function testAgentRouterCodex(connection, headers, model) {
  return testAgentRouterUpstream(connection, headers, model, "codex");
}

async function testAgentRouterGemini(connection, headers, model) {
  return testAgentRouterUpstream(connection, headers, model, "gemini");
}

async function testAgentRouterUpstream(connection, headers, model, protocol) {
  const apiKey = agentRouterAPIKey(null, headers);
  if (!apiKey) throw new Error("请输入当前 AgentRouter 提供商的 API Key 后再测试。");
  const payload = { upstream_url: "https://agentrouter.org", api_key: apiKey, protocol, model };
  for (const [name, value] of Object.entries(headers || {})) {
    if (typeof value !== "string" || !value.trim() || value.trim().startsWith("$")) continue;
    if (name.toLowerCase() === "user-agent") payload.user_agent = value.trim();
    if (name.toLowerCase() === "originator") payload.originator = value.trim();
  }
  const result = await connection.post(agentRouterPluginURL(connection, "test-upstream"), payload);
  if (result?.ok !== true) {
    const message = typeof result?.message === "string" ? result.message.trim() : "";
    const provider = protocol === "gemini" ? "Gemini" : "Codex";
    throw new Error(message || provider + " 连通性测试未收到模型回复。");
  }
  return { statusCode: result.status_code };
}
