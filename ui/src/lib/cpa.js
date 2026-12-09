import { normalizeUpstream, planProviders, providerSummaries, protocols } from "./routing.mjs";

export { normalizeUpstream };
export const boot = window.__AGENTROUTER_BOOT__;

const pluginID = encodeURIComponent(boot.plugin_id);
const resourcePath = "/v0/resource/plugins/" + pluginID + "/status";
const pagePath = location.pathname.replace(/\/+$/, "");
export const apiBase = location.origin + (pagePath.endsWith(resourcePath) ? pagePath.slice(0, -resourcePath.length) : "");
const pluginRoute = "/v0/management/plugins/" + pluginID;
const configRoute = "/v8/management/config";

function readStored(name) {
  try {
    let raw = localStorage.getItem(name);
    if (!raw) return null;
    const legacy = raw.startsWith("enc::v1::");
    if (legacy || raw.startsWith("enc::v2::")) {
      const bytes = Uint8Array.from(atob(raw.slice(9)), (char) => char.charCodeAt(0));
      const key = new TextEncoder().encode("cli-proxy-api-webui::secure-storage|" + location.host + (legacy ? "|" + navigator.userAgent : ""));
      for (let i = 0; i < bytes.length; i++) bytes[i] ^= key[i % key.length];
      raw = new TextDecoder().decode(bytes);
    }
    return JSON.parse(raw);
  } catch {
    return null;
  }
}

export function readManagementKey() {
  const persisted = readStored("cli-proxy-auth");
  const state = persisted?.state || persisted;
  if (state?.rememberPassword === false) return "";
  if (typeof state?.apiBase === "string" && state.apiBase.trim()) {
    try {
      const storedURL = new URL(state.apiBase);
      const storedPath = storedURL.pathname.replace(/\/+$/, "").replace(/\/v[08]\/management$/i, "");
      if (storedURL.origin + storedPath !== apiBase) return "";
    } catch {
      return "";
    }
  }
  if (typeof state?.managementKey === "string" && state.managementKey) return state.managementKey;
  const legacy = readStored("managementKey");
  return typeof legacy === "string" ? legacy : "";
}

export function createClient(key, rejected) {
  return async (path, { method = "GET", body, etag, signal } = {}) => {
    if (!key) throw new Error("请输入 CPA 管理密钥。");
    const headers = { Authorization: "Bearer " + key };
    if (body !== undefined) headers["Content-Type"] = "application/json";
    if (etag) headers["If-Match"] = etag;
    const response = await fetch(apiBase + path, {
      method, headers, signal, body: body === undefined ? undefined : JSON.stringify(body),
    });
    if (response.status === 401) {
      rejected();
      throw Object.assign(new Error("CPA 拒绝了管理密钥，请输入当前管理中心的登录密码。"), { status: 401 });
    }
    const text = await response.text();
    let data;
    try {
      data = text ? JSON.parse(text) : undefined;
    } catch {
      if (response.ok) throw new Error("CPA 未返回有效的 JSON 响应，请确认管理 API 地址。");
    }
    if (!response.ok) {
      const message = response.status === 412 ? "CPA 配置已更新，请重新保存。"
        : data?.message || data?.error?.message || data?.error || "CPA 请求失败（HTTP " + response.status + "）。";
      throw Object.assign(new Error(message), { status: response.status, code: data?.error });
    }
    return { data, etag: response.headers.get("ETag") };
  };
}

export async function discoverModels(client, upstream, apiKey) {
  const { data } = await client(pluginRoute + "/discover-models", {
    method: "POST",
    body: { upstream_url: normalizeUpstream(upstream), api_key: apiKey },
  });
  if (!Array.isArray(data?.models)) throw new Error("CPA 未返回有效的模型目录。");
  const models = data.models.filter((model) => typeof model?.id === "string" && model.id.trim());
  if (!models.length) throw new Error("上游模型目录为空。");
  return models;
}

export async function loadProviderSummaries(client, signal) {
  const { data } = await client(configRoute, { signal });
  return providerSummaries(data);
}

export async function saveProviders(client, { upstream, apiKey, selected, onTest }) {
  const normalized = normalizeUpstream(upstream);
  const { data, etag } = await client(configRoute);
  if (!etag || !data || typeof data !== "object" || Array.isArray(data)) {
    throw new Error("当前 CPA 的管理 API 不支持整批保存提供商。");
  }
  const plan = planProviders(data, {
    upstream: normalized, apiKey, selected, sidecarURL: boot.provider_url,
    sidecarActive: boot.status.active, pluginID: boot.plugin_id,
  });
  for (const model of plan.models.filter(({ added }) => added)) {
    onTest(model.name);
    try {
      const { data: result } = await client(pluginRoute + "/test-upstream", {
        method: "POST",
        body: { upstream_url: normalized, api_key: apiKey, model: model.name, protocol: model.protocol },
      });
      if (result?.ok !== true) throw new Error(result?.message || "上游连通性测试失败。");
      model.tested = true;
    } catch (error) {
      if (error.status === 401) throw error;
      throw new Error(model.name + "（" + protocols[model.protocol].label + "） · " + error.message);
    }
  }
  if (Object.keys(plan.patch).length) {
    onTest("");
    await client(configRoute, { method: "PATCH", etag, body: plan.patch });
  }
  return { providers: providerSummaries(plan.config), models: plan.models };
}
