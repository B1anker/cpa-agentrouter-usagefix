import { useEffect, useRef, useState } from "react";
import { createRoot } from "react-dom/client";
import {
  ArrowDown, ArrowRight, Cable, CircleAlert, CircleCheck, Clipboard, Eye, EyeOff,
  Layers3, LoaderCircle, Plus, RefreshCw, Search,
} from "lucide-react";
import { Alert, AlertDescription } from "@/components/alert";
import { Badge } from "@/components/badge";
import { Button } from "@/components/button";
import { Card, CardContent, CardDescription, CardFooter, CardHeader, CardTitle } from "@/components/card";
import { Checkbox } from "@/components/checkbox";
import { Input } from "@/components/input";
import { Label } from "@/components/label";
import {
  apiBase, boot, createClient, discoverModels, loadProviderSummaries, normalizeUpstream, readManagementKey, saveProviders,
} from "@/lib/cpa";
import { configuredModels, modelPrefix, modelProtocol, protocols } from "@/lib/routing.mjs";

const initialUpstream = boot.status.upstream || "https://agentrouter.org";

function FieldError({ id, children }) {
  return children && <p id={id} className="text-xs font-medium text-destructive" role="alert">{children}</p>;
}

function CopyableValue({ label, value }) {
  const valueRef = useRef(null);
  const [message, setMessage] = useState("");
  useEffect(() => {
    if (!message) return;
    const timeout = setTimeout(() => setMessage(""), 2500);
    return () => clearTimeout(timeout);
  }, [message]);
  async function copy() {
    try {
      await navigator.clipboard.writeText(value);
      setMessage("已复制");
    } catch {
      const selection = window.getSelection();
      if (selection && valueRef.current) {
        const range = document.createRange();
        range.selectNodeContents(valueRef.current);
        selection.removeAllRanges();
        selection.addRange(range);
      }
      setMessage("请复制选中的文本");
    }
  }
  return (
    <div className="flex min-w-0 items-center justify-between gap-2">
      <code ref={valueRef} className="min-w-0 break-all text-xs sm:text-sm">{value}</code>
      <Button type="button" variant="ghost" size="icon" className="size-11 shrink-0" onClick={copy}
        aria-label={"复制" + label + " " + value} title={"复制" + label}>
        {message === "已复制" ? <CircleCheck className="text-primary" /> : <Clipboard />}
      </Button>
      <span role="status" className="sr-only">{message}</span>
      {message && <span aria-hidden="true" className="shrink-0 text-xs text-muted-foreground">{message}</span>}
    </div>
  );
}

function SaveReceipt({ receipt }) {
  const endpoint = apiBase + "/v1";
  return (
    <CardContent className="grid gap-4 border-t pt-5">
      <div role="status" className="grid gap-1">
        <h3 id="save-result" tabIndex={-1} className="flex items-center gap-2 rounded-sm text-sm font-semibold focus-visible:outline-2 focus-visible:outline-ring">
          <CircleCheck className="size-4 text-primary" aria-hidden="true" />提供商已写入 CPA
        </h3>
      </div>
      <div className="grid gap-2 rounded-lg border bg-muted/35 px-3 py-2.5">
        <span className="text-xs font-medium text-muted-foreground">CPA 客户端地址</span>
        <CopyableValue label="连接地址" value={endpoint} />
      </div>
      <ul aria-label="本次保存的模型" className="divide-y rounded-lg border px-3">
        {receipt.models.map((model) => (
          <li key={model.id} className="grid gap-1 py-2">
            <CopyableValue label="模型 ID" value={model.id} />
            <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
              <Badge variant={model.added ? "secondary" : "outline"}>{model.added ? "本次新增" : "已有配置"}</Badge>
              <span>{protocols[model.protocol].label}</span>
              {model.tested && <span>上游测试通过</span>}
            </div>
          </li>
        ))}
      </ul>
    </CardContent>
  );
}

function Onboarding() {
  const [upstream, setUpstream] = useState(initialUpstream);
  const [apiKey, setAPIKey] = useState("");
  const [managementKey, setManagementKey] = useState("");
  const [rememberedKey, setRememberedKey] = useState(readManagementKey);
  const [showKey, setShowKey] = useState(false);
  const [catalog, setCatalog] = useState([]);
  const [selected, setSelected] = useState(new Set());
  const [search, setSearch] = useState("");
  const [manualModel, setManualModel] = useState("");
  const [saved, setSaved] = useState(null);
  const [busy, setBusy] = useState("");
  const [testingModel, setTestingModel] = useState("");
  const [fieldErrors, setFieldErrors] = useState({});
  const [notice, setNotice] = useState(null);
  const [receipt, setReceipt] = useState(null);
  const pendingFocus = useRef("");
  const configured = configuredModels(saved || [], upstream, boot.provider_url);
  const configuredNames = new Set(configured.filter(({ unified }) => unified).map(({ name }) => name));
  const existingSelectedCount = [...selected].filter((name) => configuredNames.has(name)).length;
  const query = search.trim().toLowerCase();
  const visible = catalog.filter((model) => (model.id + " " + (model.display_name || "")).toLowerCase().includes(query));
  const allVisibleSelected = visible.length > 0 && visible.every((model) => selected.has(model.id));
  const recentIDs = new Set(receipt?.models.map(({ id }) => id) || []);
  const otherConfigured = configured.filter(({ id }) => !recentIDs.has(id));
  const key = rememberedKey || managementKey.trim();

  const client = createClient(key, () => setRememberedKey(""));

  useEffect(() => {
    if (!rememberedKey) return;
    const controller = new AbortController();
    const initialClient = createClient(rememberedKey, () => setRememberedKey(""));
    loadProviderSummaries(initialClient, controller.signal).then((loaded) => {
      if (!controller.signal.aborted) setSaved((current) => current || loaded);
    }, () => {});
    return () => controller.abort();
  }, [rememberedKey]);

  useEffect(() => {
    if (busy || !pendingFocus.current) return;
    const target = document.getElementById(pendingFocus.current);
    if (target) {
      target.focus({ preventScroll: true });
      target.scrollIntoView({ block: "nearest" });
    }
    pendingFocus.current = "";
  }, [busy, catalog, fieldErrors, receipt]);

  function clearFieldError(id) {
    if (fieldErrors[id]) setFieldErrors((current) => ({ ...current, [id]: undefined }));
  }

  function resetCatalog() {
    setCatalog([]);
    setSelected(new Set());
    setSearch("");
    setNotice(null);
    setReceipt(null);
  }

  function validateConnection() {
    const errors = {};
    try {
      normalizeUpstream(upstream);
    } catch (error) {
      errors.upstream = error.message;
    }
    if (!apiKey.trim()) errors.apiKey = "请输入上游 API Key。";
    if (!key) errors.managementKey = "请输入当前 CPA 管理中心的登录密码。";
    const firstField = Object.keys(errors)[0];
    if (firstField) pendingFocus.current = firstField;
    setFieldErrors(errors);
    return !firstField;
  }

  function handleRequestError(error, area) {
    const field = error.status === 401 ? "managementKey"
      : /HTTP (401|403)\b/.test(error.message) ? "apiKey" : "";
    if (field) {
      pendingFocus.current = field;
      setFieldErrors({ [field]: error.message });
    } else {
      setNotice({ area, message: error.message });
    }
  }

  function toggleModel(id, checked) {
    setSelected((current) => {
      const next = new Set(current);
      if (checked) next.add(id);
      else next.delete(id);
      return next;
    });
  }

  function toggleVisible() {
    setSelected((current) => {
      const next = new Set(current);
      for (const model of visible) {
        if (allVisibleSelected) next.delete(model.id);
        else next.add(model.id);
      }
      return next;
    });
  }

  function addManualModel() {
    const id = manualModel.trim();
    if (!id) return;
    setCatalog((current) => current.some((model) => model.id === id) ? current : [...current, { id }]);
    toggleModel(id, true);
    setManualModel("");
    setSearch("");
  }

  async function loadCatalog(event) {
    if (busy) return;
    const fromSettings = event.currentTarget.id === "discover";
    setNotice(null);
    if (!validateConnection()) return;
    setBusy("discover");
    try {
      const models = await discoverModels(client, upstream, apiKey.trim());
      setCatalog(models);
      setSelected((current) => new Set(models.filter(({ id }) => current.has(id)).map(({ id }) => id)));
      setManualModel("");
      setSearch("");
      const loaded = await loadProviderSummaries(client);
      setSaved(loaded);
      if (fromSettings) pendingFocus.current = "catalog-title";
    } catch (error) {
      handleRequestError(error, fromSettings ? "connection" : "models");
    } finally {
      setBusy("");
    }
  }

  async function submit(event) {
    event.preventDefault();
    if (busy) return;
    if (!selected.size) {
      setNotice({ area: "models", message: "请至少选择一个模型。" });
      return;
    }
    setNotice(null);
    if (!validateConnection()) return;
    setBusy("save");
    setReceipt(null);
    try {
      const result = await saveProviders(client, { upstream, apiKey: apiKey.trim(), selected: [...selected], onTest: setTestingModel });
      setSaved(result.providers);
      setReceipt({ models: result.models });
      pendingFocus.current = "save-result";
    } catch (error) {
      handleRequestError(error, "models");
    } finally {
      setTestingModel("");
      setBusy("");
    }
  }

  return (
    <main className="mx-auto w-full max-w-6xl px-4 py-7 sm:px-8 sm:py-10">
      <header className="mb-7 flex flex-wrap items-center justify-between gap-4 sm:mb-9">
        <div className="flex items-center gap-3.5">
          <div className="grid size-11 shrink-0 place-items-center rounded-xl bg-primary text-primary-foreground">
            <Cable className="size-5" aria-hidden="true" />
          </div>
          <div>
            <h1 className="text-[1.65rem] leading-tight font-semibold tracking-tight">AgentRouter 接入</h1>
            <p className="mt-1 text-sm text-muted-foreground">发现上游模型并接入 CPA</p>
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-3">
          {boot.status.version && (
            <p className="text-sm text-muted-foreground">
              插件版本 <span className="font-mono">{boot.status.version}</span>
            </p>
          )}
          <Badge variant={boot.status.active ? "secondary" : "destructive"} className="gap-1.5 px-2.5 py-1">
            <span className="size-1.5 rounded-full bg-current" aria-hidden="true" />
            {boot.status.active ? "插件运行中" : "插件未运行"}
          </Badge>
        </div>
      </header>

      <form id="setupForm" onSubmit={submit} noValidate>
        <div className="grid items-start gap-5 lg:grid-cols-[minmax(0,0.94fr)_minmax(0,1.06fr)]">
          <Card className="gap-5 shadow-xs">
            <CardHeader>
              <CardTitle className="text-lg">连接设置</CardTitle>
            </CardHeader>
            <CardContent className="grid gap-5">
              <div className="grid gap-2">
                <Label htmlFor="upstream">上游地址</Label>
                <Input id="upstream" type="url" autoComplete="url" placeholder="https://agentrouter.org"
                  className="h-11" aria-invalid={!!fieldErrors.upstream}
                  aria-describedby={fieldErrors.upstream ? "upstream-error" : undefined}
                  value={upstream} disabled={!!busy} onChange={(event) => {
                    setUpstream(event.target.value);
                    clearFieldError("upstream");
                    resetCatalog();
                  }} />
                <FieldError id="upstream-error">{fieldErrors.upstream}</FieldError>
              </div>
              <div className="grid gap-2">
                <Label htmlFor="apiKey">上游 API Key</Label>
                <div className="flex gap-2">
                  <Input id="apiKey" type={showKey ? "text" : "password"} autoComplete="off"
                    className="h-11" aria-invalid={!!fieldErrors.apiKey} aria-describedby={fieldErrors.apiKey ? "apiKey-error" : undefined}
                    value={apiKey} disabled={!!busy} onChange={(event) => {
                      setAPIKey(event.target.value);
                      clearFieldError("apiKey");
                      resetCatalog();
                    }} />
                  <Button type="button" variant="outline" size="icon" className="size-11" aria-label={showKey ? "隐藏上游 API Key" : "显示上游 API Key"} onClick={() => setShowKey(!showKey)}>
                    {showKey ? <EyeOff /> : <Eye />}
                  </Button>
                </div>
                <FieldError id="apiKey-error">{fieldErrors.apiKey}</FieldError>
              </div>
              {!rememberedKey && (
                <div className="grid gap-2">
                  <Label htmlFor="managementKey">CPA 管理密钥</Label>
                  <Input id="managementKey" type="password" autoComplete="off" className="h-11" aria-invalid={!!fieldErrors.managementKey}
                    aria-describedby={fieldErrors.managementKey ? "managementHint managementKey-error" : "managementHint"}
                    value={managementKey} disabled={!!busy} onChange={(event) => {
                      setManagementKey(event.target.value);
                      clearFieldError("managementKey");
                    }} />
                  <p id="managementHint" className="text-xs text-muted-foreground">使用当前 CPA 管理中心的登录密码。</p>
                  <FieldError id="managementKey-error">{fieldErrors.managementKey}</FieldError>
                </div>
              )}
              {notice?.area === "connection" && (
                <Alert role="alert" variant="destructive">
                  <CircleAlert /><AlertDescription className="break-words">{notice.message}</AlertDescription>
                </Alert>
              )}
            </CardContent>
            <CardFooter className="flex flex-wrap items-center justify-between gap-3 border-t pt-4">
              <p className="text-xs text-muted-foreground">提供商前缀 <code className="rounded-sm bg-muted px-1.5 py-1 text-foreground">{modelPrefix}/</code></p>
              <Button id="discover" type="button" variant="secondary" className="min-h-11 w-full sm:w-auto" disabled={!!busy} onClick={loadCatalog}>
                {busy === "discover" ? <LoaderCircle className="animate-spin" /> : <ArrowDown />}
                {busy === "discover" ? "正在获取" : "获取模型"}
              </Button>
            </CardFooter>
          </Card>

          <Card className="gap-4 shadow-xs">
            <CardHeader className="flex flex-wrap items-start justify-between gap-3">
              <div className="grid gap-1.5">
                <CardTitle><h2 id="catalog-title" tabIndex={-1} className="rounded-sm text-lg focus-visible:outline-2 focus-visible:outline-ring">上游模型目录</h2></CardTitle>
                <CardDescription>根据模型自动选择上游协议。</CardDescription>
              </div>
              {catalog.length > 0 && (
                <Button type="button" variant="outline" className="min-h-10" disabled={!!busy} onClick={loadCatalog}>
                  <RefreshCw className={busy === "discover" ? "animate-spin" : undefined} />刷新目录
                </Button>
              )}
            </CardHeader>
            <CardContent className="grid gap-3.5">
              {catalog.length > 0 ? (
                <>
                  <div className="flex flex-wrap items-center gap-2">
                    <div className="relative min-w-36 flex-1">
                      <Search className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden="true" />
                      <Input aria-label="搜索模型" className="pl-9" value={search} onChange={(event) => setSearch(event.target.value)} placeholder="搜索模型" />
                    </div>
                    <Button type="button" variant="ghost" size="sm" className="min-h-10" disabled={!visible.length || !!busy} onClick={toggleVisible}>
                      {allVisibleSelected ? "取消全选" : "全选当前列表"}
                    </Button>
                  </div>
                  <div className="max-h-64 overflow-auto rounded-lg border" aria-label="模型列表">
                    {visible.length ? visible.map((model) => (
                      <label key={model.id} className="flex min-h-11 cursor-pointer items-center gap-3 border-b px-3.5 py-2 last:border-b-0 hover:bg-muted/60 has-[:disabled]:cursor-not-allowed">
                        <Checkbox aria-label={model.id} checked={selected.has(model.id)} disabled={!!busy} onCheckedChange={(checked) => toggleModel(model.id, checked === true)} />
                        <span className="min-w-0 flex-1">
                          <span className="block break-all font-mono text-xs font-semibold">{model.id}</span>
                          {model.display_name && model.display_name !== model.id && <span className="text-xs text-muted-foreground">{model.display_name}</span>}
                        </span>
                        <span className="flex shrink-0 flex-col items-end gap-1">
                          <Badge variant="outline">{protocols[modelProtocol(model.id)].label}</Badge>
                          {configuredNames.has(model.id) && <span className="text-xs text-muted-foreground">已接入</span>}
                        </span>
                      </label>
                    )) : <p className="p-5 text-center text-sm text-muted-foreground">没有匹配的模型。</p>}
                  </div>
                </>
              ) : (
                <div className="grid min-h-32 content-center justify-items-center gap-2 rounded-lg border border-dashed bg-muted/35 px-4 text-center" aria-live="polite">
                  <Layers3 className="mb-1 size-5 text-primary" aria-hidden="true" />
                  <p className="text-sm font-medium">{busy === "discover" ? "正在读取上游目录" : "还没有模型"}</p>
                  <p className="text-xs text-muted-foreground">在连接设置中获取目录，或手动添加模型 ID。</p>
                </div>
              )}
              <div className="flex gap-2">
                <Input aria-label="手动添加模型 ID" placeholder="手动输入模型 ID" disabled={!!busy} value={manualModel}
                  onChange={(event) => setManualModel(event.target.value)} onKeyDown={(event) => {
                    if (event.key === "Enter") {
                      event.preventDefault();
                      addManualModel();
                    }
                  }} />
                <Button type="button" variant="outline" disabled={!!busy || !manualModel.trim()} onClick={addManualModel}><Plus />添加</Button>
              </div>
              {notice?.area === "models" && (
                <Alert role="alert" variant="destructive">
                  <CircleAlert /><AlertDescription className="break-words">{notice.message}</AlertDescription>
                </Alert>
              )}
            </CardContent>
            <CardFooter className="flex flex-wrap justify-between gap-3 border-t pt-4">
              <div>
                <p className="text-sm font-medium" role="status">
                  {selected.size ? "已选 " + selected.size + " 个模型" : "请勾选要接入的模型"}
                  {selected.size > 0 && saved && (
                    <span className="ml-2 text-xs font-normal text-muted-foreground">新增 {selected.size - existingSelectedCount} · 已接入 {existingSelectedCount}</span>
                  )}
                </p>
                <p className="mt-1 text-xs text-muted-foreground">
                  {testingModel ? "正在测试 " + testingModel : "新增模型测试通过后一次写入。"}
                </p>
              </div>
              <Button id="save" type="submit" className="min-h-11 w-full sm:w-auto" disabled={!!busy || !selected.size}>
                {busy === "save" ? <LoaderCircle className="animate-spin" /> : <ArrowRight />}
                {busy === "save" ? testingModel ? "正在测试" : "正在写入 CPA" : "测试并写入 CPA"}
              </Button>
            </CardFooter>
            {receipt && <SaveReceipt receipt={receipt} />}
          </Card>
        </div>
      </form>

      {otherConfigured.length > 0 && (
        <Card className="mt-5 gap-3 py-5 shadow-xs">
          <CardHeader>
            <CardTitle>{receipt ? "其它已接入的模型" : "CPA 已接入的模型"}</CardTitle>
          </CardHeader>
          <CardContent className="divide-y">
            {otherConfigured.map(({ id, protocol: route, unified }) => (
              <div key={id} className="py-2">
                <CopyableValue label="模型 ID" value={id} />
                <p className="text-xs text-muted-foreground">{protocols[route].label}{unified ? "" : " · 兼容 ID"}</p>
              </div>
            ))}
          </CardContent>
        </Card>
      )}
    </main>
  );
}

createRoot(document.getElementById("root")).render(<Onboarding />);
