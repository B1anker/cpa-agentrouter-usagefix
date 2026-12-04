package main

import (
	_ "embed"
	"encoding/json"
	"strings"
)

//go:embed ui/assets/app.css
var onboardingCSS string

//go:embed ui/assets/app.js
var onboardingJS string

type onboardingBootData struct {
	Status      runtimeStatus `json:"status"`
	ProviderURL string        `json:"provider_url"`
	PluginID    string        `json:"plugin_id"`
}

func statusPage(status runtimeStatus) string {
	boot, _ := json.Marshal(onboardingBootData{
		Status:      status,
		ProviderURL: "http://" + strings.TrimSpace(status.Listen),
		PluginID:    pluginName,
	})
	return `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="color-scheme" content="light dark">
<title>AgentRouter 接入</title>
<style>` + onboardingCSS + `</style>
</head>
<body>
<div id="root"></div>
<script>window.__AGENTROUTER_BOOT__=` + string(boot) + `;</script>
<script>` + onboardingJS + `</script>
</body>
</html>`
}
