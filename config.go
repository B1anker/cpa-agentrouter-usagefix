package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	defaultListenURL                   = "127.0.0.1:8328"
	defaultUpstream                    = "https://agentrouter.org"
	defaultResponseHeaderTimeout       = 75 * time.Second
	defaultFirstByteTimeout            = 110 * time.Second
	defaultBootstrapRetries            = 1
	defaultRetryBackoff                = 750 * time.Millisecond
	maxRequestBodyBytes          int64 = 64 << 20
)

type lifecycleRequest struct {
	ConfigYAML    []byte `json:"config_yaml"`
	SchemaVersion uint32 `json:"schema_version"`
}

type rawPluginConfig struct {
	Enabled                      *bool  `yaml:"enabled"`
	Listen                       string `yaml:"listen"`
	UpstreamURL                  string `yaml:"upstream_url"`
	ResponseHeaderTimeoutSeconds *int   `yaml:"response_header_timeout_seconds"`
	FirstByteTimeoutSeconds      *int   `yaml:"first_byte_timeout_seconds"`
	BootstrapRetries             *int   `yaml:"bootstrap_retries"`
	RetryBackoffMS               *int   `yaml:"retry_backoff_ms"`
}

type pluginConfig struct {
	Enabled               bool
	Listen                string
	Upstream              *url.URL
	ResponseHeaderTimeout time.Duration
	FirstByteTimeout      time.Duration
	BootstrapRetries      int
	RetryBackoff          time.Duration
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

	responseHeaderTimeout, errTimeout := secondsConfig(
		cfg.ResponseHeaderTimeoutSeconds,
		defaultResponseHeaderTimeout,
		1,
		300,
		"response_header_timeout_seconds",
	)
	if errTimeout != nil {
		return pluginConfig{}, errTimeout
	}
	firstByteTimeout, errBudget := secondsConfig(
		cfg.FirstByteTimeoutSeconds,
		defaultFirstByteTimeout,
		1,
		300,
		"first_byte_timeout_seconds",
	)
	if errBudget != nil {
		return pluginConfig{}, errBudget
	}
	if firstByteTimeout < responseHeaderTimeout {
		return pluginConfig{}, errors.New("first_byte_timeout_seconds must be greater than or equal to response_header_timeout_seconds")
	}
	bootstrapRetries := defaultBootstrapRetries
	if cfg.BootstrapRetries != nil {
		bootstrapRetries = *cfg.BootstrapRetries
	}
	if bootstrapRetries < 0 || bootstrapRetries > 3 {
		return pluginConfig{}, errors.New("bootstrap_retries must be between 0 and 3")
	}
	retryBackoff := defaultRetryBackoff
	if cfg.RetryBackoffMS != nil {
		if *cfg.RetryBackoffMS < 0 || *cfg.RetryBackoffMS > 10000 {
			return pluginConfig{}, errors.New("retry_backoff_ms must be between 0 and 10000")
		}
		retryBackoff = time.Duration(*cfg.RetryBackoffMS) * time.Millisecond
	}

	return pluginConfig{
		Enabled:               enabled,
		Listen:                listenAddress,
		Upstream:              upstream,
		ResponseHeaderTimeout: responseHeaderTimeout,
		FirstByteTimeout:      firstByteTimeout,
		BootstrapRetries:      bootstrapRetries,
		RetryBackoff:          retryBackoff,
	}, nil
}

func secondsConfig(value *int, fallback time.Duration, minimum, maximum int, name string) (time.Duration, error) {
	if value == nil {
		return fallback, nil
	}
	if *value < minimum || *value > maximum {
		return 0, fmt.Errorf("%s must be between %d and %d", name, minimum, maximum)
	}
	return time.Duration(*value) * time.Second, nil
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
