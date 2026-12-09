export const modelPrefix = "agent-router";

export const protocols = {
  codex: { section: "codex", name: "agent-router-responses", label: "OpenAI Responses" },
  gemini: { section: "gemini", name: "agent-router-generate-content", label: "Gemini GenerateContent" },
  anthropic: { section: "claude", name: "agent-router-messages", label: "Claude Messages" },
  openai: { section: "openai-compatibility", name: "agent-router-chat-completions", label: "OpenAI Compatible" },
};

const protocolBySection = new Map(Object.entries(protocols).map(([protocol, { section }]) => [section, protocol]));
const verifiedModels = new Map([
  ["gpt-6.2-sol", "codex"],
  ["deepseek-v4.1-flash", "codex"],
  ["gemini-4-carbon", "gemini"],
  ["gemini-4-neon", "gemini"],
]);

export function modelProtocol(model) {
  const id = model.toLowerCase();
  const verified = verifiedModels.get(id);
  if (verified) return verified;
  const family = id.split("/").at(-1);
  if (/^(?:gpt|deepseek)(?:[-_.]|$)/.test(family)) return "codex";
  if (/^gemini(?:[-_.]|$)/.test(family)) return "gemini";
  if (/^claude(?:[-_.]|$)/.test(family)) return "anthropic";
  return "openai";
}

export function normalizeUpstream(value, versioned = false) {
  let parsed;
  try {
    parsed = new URL(value.trim());
  } catch {
    throw new Error("请输入有效的 HTTP 或 HTTPS 上游地址。");
  }
  if (!["http:", "https:"].includes(parsed.protocol) || parsed.username || parsed.password || parsed.search || parsed.hash) {
    throw new Error("请输入有效的 HTTP 或 HTTPS 上游地址。");
  }
  const path = parsed.pathname.replace(/\/+$/, "").replace(/\/v1(?:beta)?$/i, "");
  return parsed.origin + path + (versioned ? "/v1" : "");
}

function providerURL(protocol, upstream, sidecarURL) {
  if (protocol === "anthropic") return sidecarURL;
  return normalizeUpstream(upstream, protocol === "codex" || protocol === "openai");
}

function routesFor(apiKeys) {
  const routes = [];
  for (const [section, groups] of Object.entries(apiKeys)) {
    if (!Array.isArray(groups)) continue;
    for (const group of groups) {
      if (group.disabled) continue;
      for (const key of group.keys || []) {
        if (key.disabled) continue;
        const prefix = key.prefix ?? group.prefix ?? "";
        for (const model of key.models ?? group.models ?? []) {
          const alias = model.alias || model.name;
          if (!alias) continue;
          routes.push({ section, group, key, model, prefix, alias, id: prefix ? prefix + "/" + alias : alias });
        }
      }
    }
  }
  return routes;
}

function sameBase(group, base) {
  return (group["base-url"] || "").replace(/\/+$/, "") === base.replace(/\/+$/, "");
}

export function providerSummaries(config) {
  return routesFor(config["api-keys"] || {}).filter(({ prefix, section, group }) =>
    (prefix === modelPrefix || prefix.startsWith(modelPrefix + "-")) && protocolBySection.has(section) && group.name?.startsWith(modelPrefix),
  ).map(({ id, model, prefix, group, section }) => ({
    id, name: model.name, unified: prefix === modelPrefix, base: group["base-url"], protocol: protocolBySection.get(section),
  }));
}

export function configuredModels(summaries, upstream, sidecarURL) {
  try {
    const visible = summaries.filter((route) => sameBase({ "base-url": route.base }, providerURL(route.protocol, upstream, sidecarURL)));
    return [...new Map(visible.map((route) => [route.id, route])).values()];
  } catch {
    return [];
  }
}

function makeGroup(protocol, name, base, apiKey) {
  const credential = { "api-key": apiKey };
  const headers = { "User-Agent": "$User-Agent" };
  if (protocol === "codex") {
    headers.originator = "$originator";
    credential["disable-codex-cloaking"] = true;
  }
  if ((protocol === "openai" && base === "https://agentrouter.org/v1") ||
      (protocol === "gemini" && base === "https://agentrouter.org")) {
    headers["User-Agent"] = "codex_exec/0.173.0";
    headers.originator = "codex_exec";
  }
  return { name, prefix: modelPrefix, "base-url": base, keys: [credential], headers, models: [] };
}

const maskedKey = (value) => typeof value === "string" && /\*{4}|\.\.\.|…/.test(value);

export function planProviders(config, { upstream, apiKey, selected, sidecarURL, sidecarActive, pluginID }) {
  const original = config["api-keys"] || {};
  const apiKeys = structuredClone(original);
  const models = [];
  const updated = {};
  const sidecarConfig = config.plugins?.configs?.[pluginID] || {};
  const claimedNames = new Set(Object.values(apiKeys).flatMap((groups) =>
    Array.isArray(groups) ? groups.map(({ name }) => name) : [],
  ));
  let updateClaude = false;

  for (const model of new Set(selected)) {
    const protocol = modelProtocol(model);
    const { section, name } = protocols[protocol];
    const base = providerURL(protocol, upstream, sidecarURL);
    const routes = routesFor(apiKeys);
    const sameRoute = (route) => route.section === section && route.model.name === model &&
      route.key["api-key"] === apiKey && sameBase(route.group, base);
    const legacy = routes.find((route) => route.prefix.startsWith(modelPrefix + "-") && sameRoute(route));
    const alias = legacy?.alias || model;
    const id = modelPrefix + "/" + alias;
    const exact = routes.filter((route) => route.id.toLowerCase() === id.toLowerCase());
    const bare = config.routing?.["force-model-prefix"] === true ? [] :
      routes.filter((route) => route.alias.toLowerCase() === alias.toLowerCase());
    if ([...exact, ...bare].some((route) => !sameRoute(route)) || exact.length > 1) {
      throw new Error("模型 ID " + id + " 已用于其他路由，请先在 CPA 调整冲突配置。");
    }

    if (protocol === "anthropic") {
      if (!sidecarActive) throw new Error("请先启动插件的本地 HTTP 服务，再接入 Claude 模型。");
      if (sidecarConfig.upstream_url !== upstream) {
        const existingClaude = (original.claude || []).some((group) => !group.disabled && sameBase(group, sidecarURL));
        if (existingClaude && sidecarConfig.upstream_url) {
          throw new Error("已有 Claude 提供商使用另一上游，请先在 CPA 管理中心统一上游地址。");
        }
        updateClaude = true;
      }
    }

    if (exact.length) {
      models.push({ id: exact[0].id, name: model, protocol, added: false });
      continue;
    }

    const groups = apiKeys[section] ||= [];
    if (groups.some((group) => (group.keys || []).some((key) => maskedKey(key["api-key"])))) {
      throw new Error("CPA 返回了部分遮盖的密钥，无法安全更新现有配置。");
    }
    let group = groups.find((entry) => !entry.disabled && entry.prefix === modelPrefix &&
      (entry.name === name || entry.name?.startsWith(name + "-")) && sameBase(entry, base) &&
      entry.keys?.length === 1 && !entry.keys[0].disabled && entry.keys[0].prefix == null && entry.keys[0].models == null &&
      entry.keys[0]["api-key"] === apiKey);
    if (!group) {
      let groupName = name;
      for (let suffix = 2; claimedNames.has(groupName); suffix++) groupName = name + "-" + suffix;
      claimedNames.add(groupName);
      group = makeGroup(protocol, groupName, base, apiKey);
      groups.push(group);
    }
    group.models = [...(group.models || []), { ...legacy?.model, name: model, alias }];
    updated[section] = groups;
    models.push({ id, name: model, protocol, added: true });
  }

  const patch = {};
  if (Object.keys(updated).length) patch["api-keys"] = updated;
  if (updateClaude) patch.plugins = { configs: { [pluginID]: { upstream_url: upstream } } };
  return { patch, config: { ...config, "api-keys": apiKeys }, models };
}
