package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	defaultListenURL = "127.0.0.1:8328"
	defaultUpstream  = "https://agentrouter.org"
)

type lifecycleRequest struct {
	ConfigYAML    []byte `json:"config_yaml"`
	SchemaVersion uint32 `json:"schema_version"`
}

type rawPluginConfig struct {
	Enabled     *bool  `yaml:"enabled"`
	Listen      string `yaml:"listen"`
	UpstreamURL string `yaml:"upstream_url"`
}

type pluginConfig struct {
	Enabled  bool
	Listen   string
	Upstream *url.URL
}

func parseLifecycleConfig(raw []byte) (pluginConfig, error) {
	var req lifecycleRequest
	if errUnmarshal := json.Unmarshal(raw, &req); errUnmarshal != nil {
		return pluginConfig{}, fmt.Errorf("decode lifecycle request: %w", errUnmarshal)
	}
	if req.SchemaVersion == 0 {
		return pluginConfig{}, errors.New("host schema version is required")
	}

	cfg := rawPluginConfig{}
	if len(req.ConfigYAML) > 0 {
		if errUnmarshal := yaml.Unmarshal(req.ConfigYAML, &cfg); errUnmarshal != nil {
			return pluginConfig{}, fmt.Errorf("decode plugin config: %w", errUnmarshal)
		}
	}

	enabled := true
	if cfg.Enabled != nil {
		enabled = *cfg.Enabled
	}
	listenAddress := strings.TrimSpace(cfg.Listen)
	if listenAddress == "" {
		listenAddress = defaultListenURL
	}
	if errValidate := validateLoopbackListen(listenAddress); errValidate != nil {
		return pluginConfig{}, errValidate
	}

	upstreamText := strings.TrimSpace(cfg.UpstreamURL)
	if upstreamText == "" {
		upstreamText = defaultUpstream
	}
	upstream, errParse := url.Parse(upstreamText)
	if errParse != nil {
		return pluginConfig{}, fmt.Errorf("parse upstream_url: %w", errParse)
	}
	if errValidate := validateUpstream(upstream); errValidate != nil {
		return pluginConfig{}, errValidate
	}

	return pluginConfig{Enabled: enabled, Listen: listenAddress, Upstream: upstream}, nil
}

func validateLoopbackListen(address string) error {
	host, port, errSplit := net.SplitHostPort(address)
	if errSplit != nil {
		return fmt.Errorf("listen must be host:port: %w", errSplit)
	}
	if port == "" {
		return errors.New("listen port is required")
	}
	if strings.EqualFold(host, "localhost") {
		return nil
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return errors.New("listen must use a loopback address")
	}
	return nil
}

func validateUpstream(upstream *url.URL) error {
	if upstream == nil || (upstream.Scheme != "http" && upstream.Scheme != "https") {
		return errors.New("upstream_url must use http or https")
	}
	if upstream.Host == "" {
		return errors.New("upstream_url host is required")
	}
	if upstream.User != nil {
		return errors.New("upstream_url must not contain user information")
	}
	if upstream.RawQuery != "" || upstream.Fragment != "" {
		return errors.New("upstream_url must not contain a query or fragment")
	}
	return nil
}
