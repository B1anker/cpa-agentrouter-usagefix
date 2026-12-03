const assert = require("node:assert/strict");
const { readFileSync } = require("node:fs");
const { createServer } = require("node:http");
const path = require("node:path");
const { test } = require("node:test");
const { chromium } = require("playwright");

const css = readFileSync(path.join(__dirname, "../assets/app.css"), "utf8");
const app = readFileSync(path.join(__dirname, "../assets/app.js"), "utf8");
const plugin = "/v0/management/plugins/agentrouter-usagefix";
const config = "/v8/management/config";
const resource = "/v0/resource/plugins/agentrouter-usagefix/status";
const initialUpstream = "https://agentrouter.org";
const upstream = initialUpstream + "/gateway";
const providerURL = "http://127.0.0.1:8328";
const pluginVersion = "v0.0.0+test";

async function fixture(t, initialProviders = {}) {
  const providers = { claude: [], codex: [], "openai-compatibility": [], gemini: [], ...initialProviders };
  const discoveryRequests = [];
  const requests = [];
  let revision = 0;
  const pluginConfig = { upstream_url: initialUpstream };
  const pluginID = "agentrouter-usagefix";
  const server = createServer(async (request, response) => {
    if (request.url === resource) {
      response.setHeader("Content-Type", "text/html; charset=utf-8");
      const boot = { plugin_id: "agentrouter-usagefix", provider_url: providerURL,
        status: { active: true, upstream: initialUpstream, version: pluginVersion } };
      response.end("<!doctype html><html><head><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\"><style>" + css + "</style></head><body><div id=\"root\"></div>" +
        "<script>window.__AGENTROUTER_BOOT__=" + JSON.stringify(boot) + ";</script><script>" + app + "</script></body></html>");
      return;
    }
    if (request.url === "/favicon.ico") {
      response.writeHead(204).end();
      return;
    }
    const send = (data, status = 200) => response.writeHead(status, { "Content-Type": "application/json", ETag: '"' + revision + '"' })
      .end(JSON.stringify(data));
    if (request.headers.authorization !== "Bearer test-management-key") {
      send({ error: "unauthorized" }, 401);
      return;
    }
    const chunks = [];
    for await (const chunk of request) chunks.push(chunk);
    const body = chunks.length ? JSON.parse(Buffer.concat(chunks)) : undefined;
    requests.push({ path: request.url, method: request.method, body });

    if (request.url === plugin + "/discover-models") {
      discoveryRequests.push(body);
      const ids = ["gpt-6.2-sol", "gemini-4-neon", "claude-fixture", "qwen-fixture"];
      if (discoveryRequests.length === 1) ids.push("retired");
      send({ models: ids.map((id) => ({ id })) });
    } else if (request.url === plugin + "/test-upstream") {
      send(body.model === "unavailable" ? { error: "upstream_test_failed", message: "upstream returned HTTP 503" } : { ok: true });
    } else if (request.url === config && request.method === "GET") {
      send({ "api-keys": providers, plugins: { configs: { [pluginID]: pluginConfig } }, routing: { "force-model-prefix": true } });
    } else if (request.url === config && request.method === "PATCH") {
      if (request.headers["if-match"] !== '"' + revision + '"') {
        send({ error: "configuration changed" }, 412);
      } else {
        Object.assign(providers, body["api-keys"]);
        Object.assign(pluginConfig, body.plugins?.configs?.[pluginID]);
        revision++;
        send({ ok: true });
      }
    } else {
      send({ error: "not found" }, 404);
    }
  });
  await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
  t.after(() => new Promise((resolve) => server.close(resolve)));
  return { origin: "http://127.0.0.1:" + server.address().port, providers, discoveryRequests, requests, pluginConfig };
}

test("selects protocols automatically and publishes a mixed batch once", async (t) => {
  const legacy = {
    name: "agent-router-codex", prefix: "agent-router-codex", "base-url": upstream + "/v1",
    keys: [{ "api-key": "test-upstream-key" }],
    models: [{ name: "gpt-6.2-sol", alias: "gpt-6.2-sol" }],
  };
  const server = await fixture(t, { codex: [legacy] });
  const browser = await chromium.launch();
  try {
    const context = await browser.newContext({ permissions: ["clipboard-read", "clipboard-write"] });
    const page = await context.newPage();
    await page.goto(server.origin + resource);
    await page.locator("main > header").getByText("插件版本 " + pluginVersion, { exact: true }).waitFor();
    await page.getByLabel("CPA 管理密钥", { exact: true }).fill("test-management-key");
    await page.getByLabel("上游地址").fill(upstream + "/v1");
    await page.getByLabel("上游 API Key", { exact: true }).fill("test-upstream-key");
    const discover = page.getByRole("button", { name: "获取模型", exact: true });
    assert.equal(await discover.evaluate((el) => getComputedStyle(el).cursor), "pointer");
    await discover.click();
    await page.getByRole("checkbox", { name: "retired" }).waitFor();
    assert.equal(await page.getByRole("combobox", { name: "上游协议" }).count(), 0);
    assert.equal(await page.locator("#save").isDisabled(), true);
    assert.equal(await page.getByRole("checkbox", { name: "gpt-6.2-sol" }).evaluate((el) => getComputedStyle(el).cursor), "pointer");
    await page.getByRole("checkbox", { name: "gpt-6.2-sol" }).check();
    await page.getByLabel("手动添加模型 ID").fill("manual");
    await page.getByRole("button", { name: "添加", exact: true }).click();
    await page.getByRole("checkbox", { name: "manual" }).waitFor();
    await page.getByRole("button", { name: "刷新目录", exact: true }).click();
    await page.getByRole("checkbox", { name: "retired" }).waitFor({ state: "detached" });
    assert.equal(await page.getByRole("checkbox", { name: "manual" }).count(), 0);
    assert.equal(await page.getByRole("checkbox", { name: "gpt-6.2-sol" }).isChecked(), true);
    assert.deepEqual(server.discoveryRequests, Array.from({ length: 2 }, () => ({
      upstream_url: upstream, api_key: "test-upstream-key",
    })));
    await page.getByRole("button", { name: "全选当前列表", exact: true }).click();
    const save = page.getByRole("button", { name: "测试并写入 CPA", exact: true });
    await save.click();
    const receipt = page.getByRole("list", { name: "本次保存的模型" });
    await receipt.getByText("agent-router/gpt-6.2-sol", { exact: true }).waitFor();
    for (const model of ["gemini-4-neon", "claude-fixture", "qwen-fixture"]) {
      await receipt.getByText("agent-router/" + model, { exact: true }).waitFor();
    }
    const source = await receipt.getByRole("listitem").allTextContents();
    for (const label of ["OpenAI Responses", "Gemini GenerateContent", "Claude Messages", "OpenAI Compatible"]) {
      assert.ok(source.some((text) => text.includes(label)));
    }
    assert.deepEqual(server.requests.filter(({ path }) => path === plugin + "/test-upstream")
      .map(({ body }) => [body.model, body.protocol]), [
      ["gpt-6.2-sol", "codex"], ["gemini-4-neon", "gemini"], ["claude-fixture", "anthropic"], ["qwen-fixture", "openai"],
    ]);
    const writes = () => server.requests.filter(({ method }) => method === "PATCH");
    assert.equal(writes().length, 1);
    assert.equal(server.pluginConfig.upstream_url, upstream);
    assert.deepEqual(server.providers.codex[0], legacy);
    assert.equal(server.providers.codex[1].prefix, "agent-router");
    assert.equal(server.providers.codex[1].keys[0]["disable-codex-cloaking"], true);
    assert.equal(server.providers.gemini[0]["base-url"], upstream);
    assert.equal(server.providers.claude[0]["base-url"], providerURL);
    assert.equal(server.providers["openai-compatibility"][0]["base-url"], upstream + "/v1");
    await receipt.getByRole("button", { name: "复制模型 ID agent-router/gpt-6.2-sol", exact: true }).click();
    assert.equal(await page.evaluate(() => navigator.clipboard.readText()), "agent-router/gpt-6.2-sol");

    await save.click();
    await receipt.getByText("已有配置", { exact: true }).first().waitFor();
    assert.equal(writes().length, 1);
    assert.equal(server.requests.filter(({ path }) => path === plugin + "/test-upstream").length, 4);
  } finally {
    await browser.close();
  }
});

test("a conflicting unified ID or failed upstream test leaves the whole batch unchanged", async (t) => {
  const external = {
    name: "admin-custom", prefix: "agent-router", "base-url": "https://example.test/v1",
    keys: [{ "api-key": "test-external-key" }],
    models: [{ name: "other-model", alias: "gpt-6.2-sol" }],
  };
  const server = await fixture(t, { "openai-compatibility": [external] });
  const browser = await chromium.launch();
  try {
    const page = await browser.newPage();
    await page.goto(server.origin + resource);
    await page.locator("#managementKey").fill("test-management-key");
    await page.locator("#apiKey").fill("test-upstream-key");
    const add = async (model) => {
      await page.getByLabel("手动添加模型 ID").fill(model);
      await page.getByRole("button", { name: "添加", exact: true }).click();
    };
    const save = page.getByRole("button", { name: "测试并写入 CPA", exact: true });
    await add("gemini-4-neon");
    await add("gpt-6.2-sol");
    await save.click();
    await page.getByRole("alert").getByText(/模型 ID agent-router\/gpt-6.2-sol 已用于其他路由/).waitFor();
    assert.equal(server.requests.filter(({ path }) => path === plugin + "/test-upstream").length, 0);
    await page.getByRole("checkbox", { name: "gpt-6.2-sol" }).uncheck();
    await add("unavailable");
    await save.click();
    await page.getByRole("alert").getByText(/unavailable.*HTTP 503/).waitFor();
    assert.equal(server.requests.filter(({ method }) => method === "PATCH").length, 0);
    assert.deepEqual(server.providers["openai-compatibility"], [external]);
    assert.deepEqual(server.providers.gemini, []);
  } finally {
    await browser.close();
  }
});

test("mobile automatic routing and recovery from missing or rejected credentials", async (t) => {
  const server = await fixture(t);
  const browser = await chromium.launch();
  try {
    const page = await browser.newPage({ viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true });
    await page.goto(server.origin + resource);
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), 390);

    const fetchModels = page.getByRole("button", { name: "获取模型", exact: true });
    assert.equal(await fetchModels.evaluate((button) => !!button.closest('[data-slot="card"]').querySelector("#apiKey")), true);
    await fetchModels.tap();
    await page.getByText("请输入上游 API Key。", { exact: true }).waitFor();
    assert.equal(await page.evaluate(() => document.activeElement.id), "apiKey");
    assert.equal(await page.locator("#apiKey").getAttribute("aria-invalid"), "true");
    assert.equal(await page.locator("#apiKey").getAttribute("aria-describedby"), "apiKey-error");
    await page.locator("#apiKey").fill("test-upstream-key");
    await page.locator("#apiKey-error").waitFor({ state: "detached" });
    await page.locator("#managementKey").fill("wrong-management-key");
    await fetchModels.tap();
    await page.locator("#managementKey-error").waitFor();
    assert.equal(await page.evaluate(() => document.activeElement.id), "managementKey");

    await page.locator("#managementKey").fill("test-management-key");
    await fetchModels.tap();
    await page.getByRole("checkbox", { name: "gpt-6.2-sol" }).waitFor();
    assert.equal(await page.locator("#managementKey-error").count(), 0);
    await page.waitForFunction(() => document.activeElement.id === "catalog-title");
  } finally {
    await browser.close();
  }
});
