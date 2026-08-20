package main

import (
	"encoding/json"
	"strings"
)

type onboardingBootData struct {
	Status      runtimeStatus `json:"status"`
	ProviderURL string        `json:"provider_url"`
	PluginID    string        `json:"plugin_id"`
}

func statusPage(status runtimeStatus) string {
	providerURL := "http://" + strings.TrimSpace(status.Listen)
	boot, _ := json.Marshal(onboardingBootData{
		Status:      status,
		ProviderURL: providerURL,
		PluginID:    pluginName,
	})
	return onboardingPageStart + string(boot) + onboardingPageEnd
}

const onboardingPageStart = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="color-scheme" content="light dark">
<title>AgentRouter 接入</title>
<style>
:root{color-scheme:light dark;--bg:#f5f7f8;--surface:#fbfcfc;--surface-2:#eef2f3;--text:#152025;--muted:#58676e;--line:#d7dfe2;--accent:#087f5b;--accent-hover:#076c4e;--accent-text:#f5fffb;--danger:#b42318;--success:#087f5b;--radius:12px;--shadow:0 12px 30px rgba(25,48,56,.08)}
@media(prefers-color-scheme:dark){:root{--bg:#111719;--surface:#172023;--surface-2:#202b2f;--text:#edf4f5;--muted:#a5b4ba;--line:#334247;--accent:#42c99a;--accent-hover:#65d8b0;--accent-text:#09261d;--danger:#ff8a80;--success:#65d8b0;--shadow:0 16px 40px rgba(0,0,0,.28)}}
*{box-sizing:border-box}body{margin:0;background:var(--bg);color:var(--text);font:14px/1.55 ui-sans-serif,system-ui,-apple-system,BlinkMacSystemFont,"Segoe UI","PingFang SC","Microsoft YaHei",sans-serif}.shell{max-width:1040px;margin:0 auto;padding:28px 20px 48px}.top{display:grid;grid-template-columns:minmax(0,1fr) auto;gap:24px;align-items:start;margin-bottom:24px}.top h1{font-size:28px;line-height:1.2;letter-spacing:-.02em;margin:0 0 8px}.top p{margin:0;color:var(--muted);max-width:62ch}.health{display:flex;align-items:center;gap:8px;padding:8px 12px;border:1px solid var(--line);border-radius:999px;background:var(--surface);white-space:nowrap}.health-dot{width:8px;height:8px;border-radius:50%;background:var(--danger)}.health[data-active="true"] .health-dot{background:var(--success)}.layout{display:grid;grid-template-columns:minmax(0,1.4fr) minmax(280px,.6fr);gap:18px}.panel{background:var(--surface);border:1px solid var(--line);border-radius:var(--radius);box-shadow:var(--shadow)}.form-panel{padding:24px}.side{display:grid;gap:18px;align-content:start}.side .panel{padding:20px}.section-title{font-size:17px;margin:0 0 4px}.section-copy{color:var(--muted);margin:0 0 20px}.field{display:grid;gap:7px;margin:0 0 17px}.field label,.field legend{font-weight:650}.hint{font-size:12px;color:var(--muted)}input,select,button{font:inherit}input,select{width:100%;height:42px;border:1px solid var(--line);border-radius:9px;background:var(--bg);color:var(--text);padding:0 12px;outline:none}input:focus,select:focus{border-color:var(--accent);box-shadow:0 0 0 3px color-mix(in srgb,var(--accent) 18%,transparent)}.secret-wrap{display:grid;grid-template-columns:minmax(0,1fr) auto;gap:8px}.btn{min-height:42px;border:1px solid transparent;border-radius:9px;padding:9px 15px;font-weight:700;cursor:pointer;transition:background .16s ease,transform .08s ease,border-color .16s ease}.btn:active{transform:translateY(1px)}.btn:disabled{cursor:not-allowed;opacity:.55}.btn-primary{background:var(--accent);color:var(--accent-text)}.btn-primary:hover:not(:disabled){background:var(--accent-hover)}.btn-secondary{background:var(--surface-2);color:var(--text);border-color:var(--line)}.btn-secondary:hover:not(:disabled){border-color:var(--accent)}.actions{display:flex;gap:10px;flex-wrap:wrap;margin-top:20px}.actions .btn-primary{margin-left:auto}.models{border:1px solid var(--line);border-radius:9px;max-height:270px;overflow:auto;background:var(--bg)}.model-empty{color:var(--muted);padding:20px;text-align:center}.model-row{display:grid;grid-template-columns:auto minmax(0,1fr);gap:10px;padding:10px 12px;border-bottom:1px solid var(--line);align-items:start}.model-row:last-child{border-bottom:0}.model-row input{width:17px;height:17px;margin:2px 0}.model-id{font:600 13px/1.4 ui-monospace,SFMono-Regular,Consolas,monospace;overflow-wrap:anywhere}.model-name{font-size:12px;color:var(--muted);margin-top:2px}.manual{display:grid;grid-template-columns:minmax(0,1fr) auto;gap:8px;margin-top:10px}.kv{display:grid;gap:12px}.kv div{display:grid;gap:3px}.kv span{font-size:12px;color:var(--muted)}.kv code{font:600 12px/1.45 ui-monospace,SFMono-Regular,Consolas,monospace;overflow-wrap:anywhere}.flow{margin:0;padding-left:19px;color:var(--muted)}.flow li{padding:4px 0}.notice{display:none;margin-top:16px;padding:12px 14px;border:1px solid var(--line);border-radius:9px;background:var(--surface-2);overflow-wrap:anywhere}.notice[data-kind="error"]{display:block;color:var(--danger);border-color:color-mix(in srgb,var(--danger) 45%,var(--line))}.notice[data-kind="success"]{display:block;color:var(--success);border-color:color-mix(in srgb,var(--success) 45%,var(--line))}.notice[data-kind="info"]{display:block;color:var(--text)}.mgmt-field[hidden]{display:none}.cost-note{font-size:12px;color:var(--muted);margin-top:8px}.stats{display:grid;grid-template-columns:1fr 1fr;gap:10px}.stat{background:var(--surface-2);border-radius:9px;padding:12px}.stat strong{display:block;font:700 18px/1.25 ui-monospace,SFMono-Regular,Consolas,monospace}.stat span{font-size:12px;color:var(--muted)}
.field[hidden]{display:none}@media(max-width:760px){.shell{padding:20px 14px 36px}.top{grid-template-columns:1fr}.health{justify-self:start}.layout{grid-template-columns:1fr}.form-panel{padding:19px}.actions{display:grid}.actions .btn-primary{margin-left:0}.manual,.secret-wrap{grid-template-columns:1fr}.btn{width:100%}}
@media(prefers-reduced-motion:reduce){.btn{transition:none}}
</style>
</head>
<body>
<main class="shell">
  <header class="top">
    <div><h1>接入模型提供商</h1><p>选择上游协议，填写地址和 API Key。页面会自动处理 <code>/v1</code>，验证成功后写入正确的 CPA 配置。</p></div>
    <div class="health" id="health"><span class="health-dot" aria-hidden="true"></span><span id="healthText">插件状态</span></div>
  </header>
  <div class="layout">
    <section class="panel form-panel" aria-labelledby="setupTitle">
      <h2 class="section-title" id="setupTitle">上游连接</h2>
      <p class="section-copy">支持 Claude / Anthropic Messages 和 OpenAI Chat Completions 兼容协议。</p>
      <form id="setupForm" novalidate>
        <div class="field">
          <label for="protocol">上游协议</label>
          <select id="protocol" name="protocol"><option value="anthropic">Claude / Anthropic</option><option value="openai">OpenAI 兼容</option></select>
          <div class="hint" id="protocolHint">Claude 配置地址不带 <code>/v1</code>，请求时自动调用 <code>/v1/messages</code>。</div>
        </div>
        <div class="field">
          <label for="upstream">上游地址</label>
          <input id="upstream" name="upstream" type="url" autocomplete="url" required placeholder="https://agentrouter.org">
          <div class="hint" id="upstreamHint">可填写根地址或误带 <code>/v1</code>，保存时会自动移除。</div>
        </div>
        <div class="field" id="providerNameField" hidden>
          <label for="providerName">提供商名称</label>
          <input id="providerName" name="providerName" type="text" maxlength="64" placeholder="agentrouter-openai">
          <div class="hint">用于 CPA 的 OpenAI 兼容提供商标识；同名配置会更新。</div>
        </div>
        <div class="field">
          <label for="apiKey">上游 API Key</label>
          <div class="secret-wrap"><input id="apiKey" name="apiKey" type="password" autocomplete="off" required><button class="btn btn-secondary" type="button" id="toggleKey">显示</button></div>
          <div class="hint">仅用于模型发现、测试和 CPA 配置写入，插件不会保存副本。</div>
        </div>
        <div class="field mgmt-field" id="mgmtField" hidden>
          <label for="managementKey">CPA 管理密钥</label>
          <input id="managementKey" name="managementKey" type="password" autocomplete="off">
          <div class="hint">当前页面未能复用已记住的登录信息，请重新输入。不会写入浏览器存储。</div>
        </div>
        <div class="field">
          <label>可用模型</label>
          <div class="models" id="models" aria-live="polite"><div class="model-empty">点击“获取模型”后在这里选择</div></div>
          <div class="manual"><input id="manualModel" type="text" placeholder="自动发现失败时手动输入模型 ID"><button class="btn btn-secondary" type="button" id="addModel">添加模型</button></div>
        </div>
        <div class="notice" id="notice" role="status" aria-live="polite"></div>
        <div class="actions">
          <button class="btn btn-secondary" type="button" id="discover">获取模型</button>
          <button class="btn btn-primary" type="submit" id="save">测试并写入 CPA</button>
        </div>
        <div class="cost-note">连通性测试会向所选模型发送一次最多输出 1 Token 的请求，可能产生极少量费用。</div>
      </form>
    </section>
    <aside class="side">
      <section class="panel">
        <h2 class="section-title">写入内容</h2>
        <p class="section-copy">无需再去 AI 提供商页面手动拼地址。</p>
        <div class="kv">
          <div><span>CPA 提供商类型</span><strong id="providerType">Claude API Key</strong></div>
          <div><span>提供商服务地址</span><code id="providerURL"></code></div>
          <div><span id="upstreamSummaryLabel">插件上游地址</span><code id="upstreamSummary"></code></div>
        </div>
      </section>
      <section class="panel">
        <h2 class="section-title">执行顺序</h2>
        <ol class="flow"><li>按协议规范化服务地址</li><li>读取模型并发送最小测试请求</li><li id="routingStep">更新 Claude 修复插件上游</li><li id="configStep">合并写入 CPA Claude 配置</li></ol>
      </section>
      <section class="panel">
        <h2 class="section-title">运行统计</h2>
        <div class="stats"><div class="stat"><strong id="requests">0</strong><span>代理请求</span></div><div class="stat"><strong id="rewritten">0</strong><span>已修正事件</span></div></div>
      </section>
    </aside>
  </div>
</main>
<script>window.__AGENTROUTER_BOOT__=`

const onboardingPageEnd = `;</script>
<script>
(() => {
  'use strict';
  const boot = window.__AGENTROUTER_BOOT__;
  const byId = (id) => document.getElementById(id);
  const form = byId('setupForm');
  const protocol = byId('protocol');
  const upstream = byId('upstream');
  const apiKey = byId('apiKey');
  const providerName = byId('providerName');
  const managementKey = byId('managementKey');
  const modelsBox = byId('models');
  const notice = byId('notice');
  const discoverButton = byId('discover');
  const saveButton = byId('save');
  const pluginRoute = '/v0/management/plugins/' + encodeURIComponent(boot.plugin_id);
  let discoveredModels = [];

  function decodeStored(raw) {
    if (!raw) return null;
    try {
      if (raw.startsWith('enc::v1::')) {
        const encrypted = Uint8Array.from(atob(raw.slice(9)), (c) => c.charCodeAt(0));
        const key = new TextEncoder().encode('cli-proxy-api-webui::secure-storage|' + location.host + '|' + navigator.userAgent);
        const decoded = new Uint8Array(encrypted.length);
        for (let i = 0; i < encrypted.length; i++) decoded[i] = encrypted[i] ^ key[i % key.length];
        raw = new TextDecoder().decode(decoded);
      }
      return JSON.parse(raw);
    } catch (_) { return null; }
  }

  function readManagementContext() {
    const persisted = decodeStored(localStorage.getItem('cli-proxy-auth'));
    const state = persisted && (persisted.state || persisted);
    let key = state && state.managementKey ? String(state.managementKey) : '';
    let base = state && state.apiBase ? String(state.apiBase) : location.origin;
    if (!key) {
      const legacy = decodeStored(localStorage.getItem('managementKey'));
      if (typeof legacy === 'string') key = legacy;
    }
    base = base.trim().replace(/\/$/, '').replace(/\/v0\/management$/, '') || location.origin;
    return { key, base };
  }

  const context = readManagementContext();
  if (!context.key) byId('mgmtField').hidden = false;
  function currentManagementKey() { return context.key || managementKey.value.trim(); }
  function endpoint(path) { return context.base + path; }

  function setNotice(kind, message) {
    notice.dataset.kind = kind || '';
    notice.textContent = message || '';
  }

  function setBusy(button, busy, label) {
    if (!button.dataset.label) button.dataset.label = button.textContent;
    button.disabled = busy;
    button.textContent = busy ? label : button.dataset.label;
  }

  async function apiFetch(path, options = {}) {
    const key = currentManagementKey();
    if (!key) throw new Error('请输入 CPA 管理密钥');
    const headers = new Headers(options.headers || {});
    headers.set('Authorization', 'Bearer ' + key);
    if (options.body) headers.set('Content-Type', 'application/json');
    const response = await fetch(endpoint(path), { ...options, headers });
    const text = await response.text();
    let data = null;
    try { data = text ? JSON.parse(text) : {}; } catch (_) { data = { message: text }; }
    if (!response.ok) throw new Error((data && (data.message || data.error)) || ('HTTP ' + response.status));
    return data;
  }

  function normalizedUpstreamURL() {
    const raw = upstream.value.trim();
    if (!raw) throw new Error('请输入上游地址');
    let parsed;
    try { parsed = new URL(raw); } catch (_) { throw new Error('请输入有效的 HTTP 或 HTTPS 地址'); }
    let path = parsed.pathname.replace(/\/+$/, '');
    if (protocol.value === 'openai') {
      if (!/\/v1$/i.test(path)) path += '/v1';
    } else {
      path = path.replace(/\/v1$/i, '');
    }
    parsed.pathname = path || '/'; parsed.search = ''; parsed.hash = '';
    return parsed.toString().replace(/\/$/, '');
  }

  function setupPayload(model) {
    const payload = { protocol: protocol.value, upstream_url: normalizedUpstreamURL(), api_key: apiKey.value.trim() };
    if (model) payload.model = model;
    if (!payload.api_key) throw new Error('请输入上游 API Key');
    return payload;
  }

  function inferredProviderName() {
    const explicit = providerName.value.trim();
    if (explicit) return explicit;
    try { return new URL(normalizedUpstreamURL()).hostname.replace(/[^a-zA-Z0-9_-]+/g, '-').replace(/^-|-$/g, '') || 'openai-provider'; }
    catch (_) { return 'openai-provider'; }
  }

  function syncProtocolUI() {
    const openai = protocol.value === 'openai';
    byId('providerNameField').hidden = !openai;
    byId('protocolHint').innerHTML = openai ? 'OpenAI 兼容配置地址需要以 <code>/v1</code> 结尾。' : 'Claude 配置地址不带 <code>/v1</code>，请求时自动调用 <code>/v1/messages</code>。';
    byId('upstreamHint').innerHTML = openai ? '可填写根地址，保存时会自动补齐 <code>/v1</code>；已带时不会重复。' : '可填写根地址或误带 <code>/v1</code>，保存时会自动移除。';
    byId('providerType').textContent = openai ? 'OpenAI Compatibility' : 'Claude API Key';
    byId('upstreamSummaryLabel').textContent = openai ? '规范化上游地址' : '插件上游地址';
    byId('routingStep').textContent = openai ? 'OpenAI 流量直连上游，不经过 Claude 插件' : '更新 Claude 修复插件上游';
    byId('configStep').textContent = openai ? '合并写入 CPA OpenAI 兼容配置' : '合并写入 CPA Claude 配置';
    updateAddressSummary();
  }

  function updateAddressSummary() {
    let normalized = upstream.value.trim() || '尚未填写';
    try { normalized = normalizedUpstreamURL(); } catch (_) {}
    byId('upstreamSummary').textContent = normalized;
    byId('providerURL').textContent = protocol.value === 'openai' ? normalized : boot.provider_url;
  }

  function renderModels() {
    modelsBox.replaceChildren();
    if (!discoveredModels.length) {
      const empty = document.createElement('div');
      empty.className = 'model-empty'; empty.textContent = '没有可选模型，请自动获取或手动添加';
      modelsBox.appendChild(empty); return;
    }
    discoveredModels.forEach((model) => {
      const label = document.createElement('label'); label.className = 'model-row';
      const checkbox = document.createElement('input'); checkbox.type = 'checkbox'; checkbox.checked = true; checkbox.value = model.id;
      const text = document.createElement('span');
      const id = document.createElement('span'); id.className = 'model-id'; id.textContent = model.id; text.appendChild(id);
      if (model.display_name) { const name = document.createElement('div'); name.className = 'model-name'; name.textContent = model.display_name; text.appendChild(name); }
      label.append(checkbox, text); modelsBox.appendChild(label);
    });
  }

  function selectedModels() {
    return Array.from(modelsBox.querySelectorAll('input[type="checkbox"]:checked')).map((item) => item.value);
  }

  async function discoverModels() {
    setBusy(discoverButton, true, '正在获取'); setNotice('info', '正在连接上游并读取模型列表...');
    try {
      const data = await apiFetch(pluginRoute + '/discover-models', { method: 'POST', body: JSON.stringify(setupPayload()) });
      if (data.base_url) upstream.value = data.base_url;
      discoveredModels = Array.isArray(data.models) ? data.models : [];
      renderModels(); updateAddressSummary(); setNotice('success', '已获取 ' + discoveredModels.length + ' 个模型，请确认勾选范围。');
    } catch (error) { setNotice('error', error.message || String(error)); }
    finally { setBusy(discoverButton, false); }
  }

  function sanitizedClaudeEntries(data) {
    const entries = Array.isArray(data && data['claude-api-key']) ? data['claude-api-key'] : [];
    return entries.map((item) => {
      const copy = { ...item }; delete copy['auth-index']; delete copy.auth_index;
      const key = String(copy['api-key'] || '');
      if (key.includes('...') || key.includes('****')) throw new Error('CPA 返回了脱敏的现有密钥，为避免覆盖损坏配置，已停止写入。请升级 CPA 后重试。');
      return copy;
    });
  }

  function mergeClaudeEntry(entries, payload, models) {
    const providerURL = boot.provider_url;
    const next = {
      'api-key': payload.api_key,
      'base-url': providerURL,
      'headers': { 'User-Agent': 'claude-cli/2.1.235 (external, cli)' },
      'models': models.map((name) => ({ name }))
    };
    const index = entries.findIndex((item) => String(item['api-key'] || '') === payload.api_key && String(item['base-url'] || '').replace(/\/$/, '') === providerURL.replace(/\/$/, ''));
    if (index >= 0) entries[index] = { ...entries[index], ...next };
    else entries.push(next);
    return entries;
  }

  function sanitizedOpenAIEntries(data) {
    const entries = Array.isArray(data && data['openai-compatibility']) ? data['openai-compatibility'] : [];
    return entries.map((item) => {
      const copy = { ...item };
      copy['api-key-entries'] = Array.isArray(copy['api-key-entries']) ? copy['api-key-entries'].map((entry) => {
        const keyEntry = { ...entry }; delete keyEntry['auth-index']; delete keyEntry.auth_index;
        const key = String(keyEntry['api-key'] || '');
        if (key.includes('...') || key.includes('****')) throw new Error('CPA 返回了脱敏的现有 OpenAI 密钥，为避免覆盖损坏配置，已停止写入。');
        return keyEntry;
      }) : [];
      return copy;
    });
  }

  function mergeOpenAIEntry(entries, payload, models) {
    const name = inferredProviderName();
    const next = {
      name,
      disabled: false,
      'base-url': payload.upstream_url,
      'api-key-entries': [{ 'api-key': payload.api_key }],
      models: models.map((model) => ({ name: model, alias: model }))
    };
    const index = entries.findIndex((item) => String(item.name || '').toLowerCase() === name.toLowerCase());
    if (index >= 0) entries[index] = { ...entries[index], ...next };
    else entries.push(next);
    return entries;
  }

  async function testAndSave(event) {
    event.preventDefault();
    const models = selectedModels();
    if (!models.length) { setNotice('error', '请至少选择一个模型'); return; }
    setBusy(saveButton, true, '正在测试并写入'); setNotice('info', '正在发送最小测试请求...');
    let oldPluginConfig = null;
    let pluginUpdated = false;
    try {
      const payload = setupPayload(models[0]);
      const tested = await apiFetch(pluginRoute + '/test-upstream', { method: 'POST', body: JSON.stringify(payload) });
      if (tested.base_url) { payload.upstream_url = tested.base_url; upstream.value = tested.base_url; updateAddressSummary(); }
      setNotice('info', '测试通过，耗时 ' + tested.latency_ms + ' ms。正在合并 CPA 配置...');
      if (payload.protocol === 'openai') {
        const openAIConfig = await apiFetch('/v0/management/openai-compatibility');
        const entries = mergeOpenAIEntry(sanitizedOpenAIEntries(openAIConfig), payload, models);
        await apiFetch('/v0/management/openai-compatibility', { method: 'PUT', body: JSON.stringify(entries) });
        setNotice('success', '接入完成。已写入 CPA OpenAI 兼容提供商，服务地址为 ' + payload.upstream_url);
      } else {
        const [pluginConfig, claudeConfig] = await Promise.all([
          apiFetch('/v0/management/plugins/' + encodeURIComponent(boot.plugin_id) + '/config'),
          apiFetch('/v0/management/claude-api-key')
        ]);
        oldPluginConfig = pluginConfig || {};
        const entries = mergeClaudeEntry(sanitizedClaudeEntries(claudeConfig), payload, models);
        await apiFetch('/v0/management/plugins/' + encodeURIComponent(boot.plugin_id) + '/config', { method: 'PATCH', body: JSON.stringify({ upstream_url: payload.upstream_url }) });
        pluginUpdated = true;
        await apiFetch('/v0/management/claude-api-key', { method: 'PUT', body: JSON.stringify(entries) });
        setNotice('success', '接入完成。插件上游和 CPA Claude 提供商已写入，服务地址为 ' + boot.provider_url);
      }
    } catch (error) {
      if (pluginUpdated && oldPluginConfig) {
        try { await apiFetch('/v0/management/plugins/' + encodeURIComponent(boot.plugin_id) + '/config', { method: 'PATCH', body: JSON.stringify({ upstream_url: oldPluginConfig.upstream_url || boot.status.upstream }) }); }
        catch (_) { setNotice('error', (error.message || String(error)) + '；插件上游自动回滚失败，请检查插件配置。'); return; }
      }
      setNotice('error', error.message || String(error));
    } finally { setBusy(saveButton, false); }
  }

  upstream.value = boot.status.upstream || 'https://agentrouter.org';
  syncProtocolUI();
  byId('requests').textContent = String(boot.status.requests || 0);
  byId('rewritten').textContent = String(boot.status.rewritten_lines || 0);
  byId('health').dataset.active = String(Boolean(boot.status.active));
  byId('healthText').textContent = boot.status.active ? '插件运行中' : '插件未运行';
  upstream.addEventListener('input', updateAddressSummary);
  protocol.addEventListener('change', () => { discoveredModels = []; renderModels(); setNotice('', ''); syncProtocolUI(); });
  byId('toggleKey').addEventListener('click', () => { const show = apiKey.type === 'password'; apiKey.type = show ? 'text' : 'password'; byId('toggleKey').textContent = show ? '隐藏' : '显示'; });
  byId('addModel').addEventListener('click', () => { const input = byId('manualModel'); const id = input.value.trim(); if (!id) return; if (!discoveredModels.some((item) => item.id === id)) discoveredModels.push({ id }); input.value = ''; renderModels(); });
  discoverButton.addEventListener('click', discoverModels);
  form.addEventListener('submit', testAndSave);
})();
</script>
</body>
</html>`
