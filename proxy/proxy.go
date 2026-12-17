// Package proxy defines the shared proxy policy and URL contract used by
// processkit consumers.
package proxy

import (
	"fmt"
	"net/url"
	"runtime"
	"strings"
)

// Mode describes how a caller selects the effective outbound proxy.
type Mode string

const (
	// ModeInherit uses the caller's configured default. Resolve it before starting a process.
	ModeInherit Mode = "inherit"
	// ModeSystem uses proxy variables inherited from the current process environment.
	ModeSystem Mode = "system"
	// ModeCustom uses the URL in Policy.URL.
	ModeCustom Mode = "custom"
	// ModeDirect bypasses proxy environment variables.
	ModeDirect Mode = "direct"
)

const (
	// SchemeHTTP identifies an HTTP proxy URL.
	SchemeHTTP = "http"
	// SchemeHTTPS identifies an HTTPS proxy URL.
	SchemeHTTPS = "https"
	// SchemeSOCKS5 identifies a SOCKS5 proxy URL.
	SchemeSOCKS5    = "socks5"
	maximumURLBytes = 2048
)

const (
	httpProxyEnvironment  = "HTTP_PROXY"
	httpsProxyEnvironment = "HTTPS_PROXY"
	allProxyEnvironment   = "ALL_PROXY"
	ftpProxyEnvironment   = "FTP_PROXY"
	noProxyEnvironment    = "NO_PROXY"
)

var proxyEnvironmentNames = []string{
	httpProxyEnvironment, "http_proxy",
	httpsProxyEnvironment, "https_proxy",
	allProxyEnvironment, "all_proxy",
	ftpProxyEnvironment, "ftp_proxy",
}

var systemProxyEnvironmentNames = append(append([]string(nil), proxyEnvironmentNames...), noProxyEnvironment, "no_proxy")

// Policy selects an inherited, process-environment, custom, or direct proxy route.
// ModeInherit is a configuration value and must be resolved by the application
// before passing a policy to process execution.
type Policy struct {
	Mode Mode   `json:"mode" yaml:"mode"`
	URL  string `json:"url,omitempty" yaml:"url,omitempty"`
}

// Configured reports whether the policy contains a custom proxy URL.
func (policy Policy) Configured() bool {
	return strings.TrimSpace(policy.URL) != ""
}

// ValidateURL accepts absolute HTTP, HTTPS, and SOCKS5 proxy URLs.
func ValidateURL(value string) error {
	if value == "" {
		return nil
	}
	if len(value) > maximumURLBytes || strings.ContainsAny(value, "\r\n\t ") {
		return fmt.Errorf("proxy URL must be an absolute HTTP, HTTPS, or SOCKS5 URL")
	}
	parsed, err := url.ParseRequestURI(value)
	if err != nil || parsed.Hostname() == "" || !supportedScheme(parsed.Scheme) {
		return fmt.Errorf("proxy URL must be an absolute HTTP, HTTPS, or SOCKS5 URL")
	}
	return nil
}

// ValidateMode reports whether mode is part of the shared proxy policy contract.
func ValidateMode(mode Mode) error {
	switch Mode(strings.ToLower(strings.TrimSpace(string(mode)))) {
	case ModeInherit, ModeSystem, ModeCustom, ModeDirect:
		return nil
	default:
		return fmt.Errorf("proxy mode must be inherit, system, custom, or direct")
	}
}

// Normalize validates a policy and removes URLs that are not used by its mode.
func Normalize(policy Policy) (Policy, error) {
	policy.Mode = Mode(strings.ToLower(strings.TrimSpace(string(policy.Mode))))
	policy.URL = strings.TrimSpace(policy.URL)
	if policy.Mode == "" {
		if policy.URL == "" {
			policy.Mode = ModeInherit
		} else {
			policy.Mode = ModeCustom
		}
	}
	if err := ValidateMode(policy.Mode); err != nil {
		return Policy{}, err
	}
	switch policy.Mode {
	case ModeInherit, ModeSystem, ModeDirect:
		policy.URL = ""
	case ModeCustom:
		if policy.URL == "" {
			return Policy{}, fmt.Errorf("custom proxy URL must not be empty")
		}
		if err := ValidateURL(policy.URL); err != nil {
			return Policy{}, err
		}
	}
	return policy, nil
}

// Resolve converts an override into an effective policy using the configured global URL.
func Resolve(globalURL string, override Policy) (Policy, error) {
	globalURL = strings.TrimSpace(globalURL)
	if err := ValidateURL(globalURL); err != nil {
		return Policy{}, fmt.Errorf("global proxy URL: %w", err)
	}
	normalized, err := Normalize(override)
	if err != nil {
		return Policy{}, err
	}
	if normalized.Mode != ModeInherit {
		return normalized, nil
	}
	if globalURL == "" {
		return Policy{Mode: ModeDirect}, nil
	}
	return Policy{Mode: ModeCustom, URL: globalURL}, nil
}

// ApplyEnvironment returns environment overrides for the effective process route.
// It expects an already resolved policy; ModeInherit is rejected.
func ApplyEnvironment(environment map[string]string, policy Policy) (map[string]string, error) {
	return applyEnvironmentForOS(environment, policy, runtime.GOOS == "windows")
}

func applyEnvironmentForOS(environment map[string]string, policy Policy, windows bool) (map[string]string, error) {
	normalized, err := Normalize(policy)
	if err != nil {
		return nil, err
	}
	if normalized.Mode == ModeInherit {
		return nil, fmt.Errorf("inherited proxy policy must be resolved before process execution")
	}
	merged := cloneEnvironment(environment)
	switch normalized.Mode {
	case ModeSystem:
		removeEnvironmentNames(merged, systemProxyEnvironmentNames, windows)
	case ModeDirect:
		setProxyEnvironment(merged, "", windows)
	case ModeCustom:
		setProxyEnvironment(merged, normalized.URL, windows)
	}
	return merged, nil
}

func supportedScheme(scheme string) bool {
	switch scheme {
	case SchemeHTTP, SchemeHTTPS, SchemeSOCKS5:
		return true
	default:
		return false
	}
}

func cloneEnvironment(environment map[string]string) map[string]string {
	clone := make(map[string]string, len(environment)+len(proxyEnvironmentNames))
	for name, value := range environment {
		clone[name] = value
	}
	return clone
}

func removeEnvironmentNames(environment map[string]string, names []string, windows bool) {
	for name := range environment {
		for _, candidate := range names {
			if sameEnvironmentName(name, candidate, windows) {
				delete(environment, name)
				break
			}
		}
	}
}

func setProxyEnvironment(environment map[string]string, proxyURL string, windows bool) {
	if windows {
		removeEnvironmentNames(environment, proxyEnvironmentNames, true)
		for _, name := range []string{httpProxyEnvironment, httpsProxyEnvironment, allProxyEnvironment, ftpProxyEnvironment} {
			environment[name] = proxyURL
		}
		return
	}
	for _, name := range proxyEnvironmentNames {
		environment[name] = proxyURL
	}
}

func sameEnvironmentName(left, right string, windows bool) bool {
	if windows {
		return strings.EqualFold(left, right)
	}
	return left == right
}
