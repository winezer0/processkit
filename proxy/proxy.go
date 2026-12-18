// Package proxy defines the shared proxy policy and URL contract used by
// processkit consumers.
package proxy

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"runtime"
	"strconv"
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
	SchemeSOCKS5 = "socks5"
	// SchemeSOCKS5H identifies a SOCKS5 proxy URL using the socks5h scheme.
	SchemeSOCKS5H                 = "socks5h"
	maximumURLBytes               = 4096
	maximumCredentialBytes        = 255
	socksShareScheme              = "socks"
	invalidProxyURLMessage        = "proxy URL must be an absolute HTTP, HTTPS, SOCKS5, or SOCKS5H URL"
	unsupportedProxySchemeMessage = "unsupported proxy scheme"
	invalidProxyPortMessage       = "proxy port must be between 1 and 65535"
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

var errInvalidProxyShareURL = errors.New("invalid proxy share URL")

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

// ValidateURL accepts canonical proxy URLs and supported proxy share links.
// Errors never include the input value, which may contain credentials.
func ValidateURL(value string) error {
	_, err := NormalizeURL(value)
	return err
}

// NormalizeURL validates a proxy URL and converts supported share links to a
// canonical URL. It supports SOCKS share links and Base64-encoded credentials
// with optional label fragments for HTTP, HTTPS, SOCKS5, and SOCKS5H URLs.
func NormalizeURL(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	if len(value) > maximumURLBytes || strings.ContainsAny(value, "\r\n\t ") {
		return "", fmt.Errorf(invalidProxyURLMessage)
	}
	if schemeEnd := strings.Index(value, "://"); schemeEnd > 0 {
		scheme := strings.ToLower(value[:schemeEnd])
		proxyScheme, supported := normalizedShareScheme(scheme)
		shareValue := value[schemeEnd+3:]
		if scheme == socksShareScheme {
			return normalizeProxyShareURL(shareValue, SchemeSOCKS5)
		}
		if supported && (strings.Contains(shareValue, "#") || hasEncodedShareCredentials(shareValue)) {
			return normalizeProxyShareURL(shareValue, proxyScheme)
		}
	}
	if err := validateProxyURL(value); err != nil {
		return "", err
	}
	return value, nil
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
		normalizedURL, err := NormalizeURL(policy.URL)
		if err != nil {
			return Policy{}, err
		}
		policy.URL = normalizedURL
	}
	return policy, nil
}

// Resolve converts an override into an effective policy using the configured global URL.
func Resolve(globalURL string, override Policy) (Policy, error) {
	globalURL = strings.TrimSpace(globalURL)
	normalizedGlobalURL, err := NormalizeURL(globalURL)
	if err != nil {
		return Policy{}, fmt.Errorf("global proxy URL: %w", err)
	}
	normalized, err := Normalize(override)
	if err != nil {
		return Policy{}, err
	}
	if normalized.Mode != ModeInherit {
		return normalized, nil
	}
	if normalizedGlobalURL == "" {
		return Policy{Mode: ModeDirect}, nil
	}
	return Policy{Mode: ModeCustom, URL: normalizedGlobalURL}, nil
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
	case SchemeHTTP, SchemeHTTPS, SchemeSOCKS5, SchemeSOCKS5H:
		return true
	default:
		return false
	}
}

func normalizedShareScheme(value string) (string, bool) {
	switch value {
	case SchemeHTTP, SchemeHTTPS, SchemeSOCKS5, SchemeSOCKS5H:
		return value, true
	case socksShareScheme:
		return SchemeSOCKS5, true
	default:
		return "", false
	}
}

func hasEncodedShareCredentials(value string) bool {
	if comment := strings.IndexByte(value, '#'); comment >= 0 {
		value = value[:comment]
	}
	separator := strings.LastIndexByte(value, '@')
	if separator <= 0 {
		return false
	}
	_, _, err := decodeShareCredentials(value[:separator])
	return err == nil
}

func normalizeProxyShareURL(value, scheme string) (string, error) {
	if comment := strings.IndexByte(value, '#'); comment >= 0 {
		value = value[:comment]
	}
	if value == "" || strings.Contains(value, "?") {
		return "", errInvalidProxyShareURL
	}
	var encodedCredentials string
	if separator := strings.LastIndexByte(value, '@'); separator >= 0 {
		encodedCredentials = value[:separator]
		value = value[separator+1:]
		if encodedCredentials == "" {
			return "", errInvalidProxyShareURL
		}
	}
	parsed, err := url.Parse(scheme + "://" + value)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil {
		return "", errInvalidProxyShareURL
	}
	if err := validateProxyURL(parsed.String()); err != nil {
		return "", err
	}
	if encodedCredentials != "" {
		username, password, err := decodeShareCredentials(encodedCredentials)
		if err != nil {
			return "", err
		}
		parsed.User = url.UserPassword(username, password)
	}
	return parsed.String(), nil
}

func decodeShareCredentials(value string) (string, string, error) {
	decodedValue, err := url.PathUnescape(value)
	if err != nil {
		return "", "", errInvalidProxyShareURL
	}
	encodings := []*base64.Encoding{
		base64.RawURLEncoding,
		base64.URLEncoding,
		base64.RawStdEncoding,
		base64.StdEncoding,
	}
	var decoded []byte
	for _, encoding := range encodings {
		decoded, err = encoding.DecodeString(decodedValue)
		if err == nil {
			break
		}
	}
	if err != nil {
		return "", "", errInvalidProxyShareURL
	}
	username, password, ok := strings.Cut(string(decoded), ":")
	if !ok || username == "" || password == "" || len(username) > maximumCredentialBytes || len(password) > maximumCredentialBytes {
		return "", "", errInvalidProxyShareURL
	}
	return username, password, nil
}

func validateProxyURL(value string) error {
	if value == "" {
		return nil
	}
	parsed, err := url.Parse(value)
	if err != nil || len(value) > maximumURLBytes || strings.ContainsAny(value, " \t\r\n") || parsed.Hostname() == "" || parsed.Opaque != "" || parsed.ForceQuery || parsed.Fragment != "" || parsed.RawQuery != "" || (parsed.Path != "" && parsed.Path != "/") {
		return fmt.Errorf(invalidProxyURLMessage)
	}
	if !supportedScheme(parsed.Scheme) {
		return fmt.Errorf(unsupportedProxySchemeMessage)
	}
	if parsed.Port() != "" {
		port, err := strconv.Atoi(parsed.Port())
		if err != nil || port < 1 || port > 65535 {
			return fmt.Errorf(invalidProxyPortMessage)
		}
	}
	return nil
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
