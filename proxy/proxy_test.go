package proxy

import (
	"encoding/base64"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestNormalizePolicies(t *testing.T) {
	tests := []struct {
		name    string
		policy  Policy
		want    Policy
		wantErr bool
	}{
		{name: "empty defaults to inherit", want: Policy{Mode: ModeInherit}},
		{name: "URL defaults to custom", policy: Policy{URL: " http://proxy.example:8080 "}, want: Policy{Mode: ModeCustom, URL: "http://proxy.example:8080"}},
		{name: "custom share URL is normalized", policy: Policy{Mode: ModeCustom, URL: "socks://dXNlcjpwYXNz@proxy.example:1080#label"}, want: Policy{Mode: ModeCustom, URL: "socks5://user:pass@proxy.example:1080"}},
		{name: "system drops unused URL", policy: Policy{Mode: ModeSystem, URL: "http://stale.example:8080"}, want: Policy{Mode: ModeSystem}},
		{name: "direct drops unused URL", policy: Policy{Mode: ModeDirect, URL: "http://stale.example:8080"}, want: Policy{Mode: ModeDirect}},
		{name: "custom requires URL", policy: Policy{Mode: ModeCustom}, wantErr: true},
		{name: "unknown mode", policy: Policy{Mode: "automatic"}, wantErr: true},
		{name: "invalid custom URL", policy: Policy{Mode: ModeCustom, URL: "ftp://proxy.example"}, wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := Normalize(test.policy)
			if (err != nil) != test.wantErr {
				t.Fatalf("Normalize() error = %v, wantErr %t", err, test.wantErr)
			}
			if err == nil && got != test.want {
				t.Fatalf("Normalize() = %#v, want %#v", got, test.want)
			}
		})
	}
}

func TestValidateURLProtocols(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		wantErr bool
	}{
		{name: "empty", value: ""},
		{name: "HTTP", value: "http://proxy.example:8080"},
		{name: "HTTPS", value: "https://proxy.example:8443"},
		{name: "SOCKS5", value: "socks5://proxy.example:1080"},
		{name: "SOCKS5H rejected", value: "socks5h://proxy.example:1080", wantErr: true},
		{name: "SOCKS share URL", value: "socks://dXNlcjpwYXNz@proxy.example:1080#label"},
		{name: "missing scheme", value: "proxy.example:8080", wantErr: true},
		{name: "unsupported scheme", value: "ftp://proxy.example:21", wantErr: true},
		{name: "whitespace", value: "http://proxy example:8080", wantErr: true},
		{name: "path", value: "http://proxy.example:8080/path", wantErr: true},
		{name: "query", value: "http://proxy.example:8080?mode=1", wantErr: true},
		{name: "zero port", value: "http://proxy.example:0", wantErr: true},
		{name: "invalid port", value: "http://proxy.example:65536", wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := ValidateURL(test.value); (err != nil) != test.wantErr {
				t.Fatalf("ValidateURL(%q) error = %v, wantErr %t", test.value, err, test.wantErr)
			}
		})
	}
}

func TestNormalizeProxyShareLinkCredentials(t *testing.T) {
	tests := []struct {
		name, value, scheme, username, password string
	}{
		{name: "SOCKS alias with URL-safe credentials", value: "socks://c29ja3MtdXNlcjpzb2Nrcy1wYXNz@proxy.example:1080#label", scheme: SchemeSOCKS5, username: "socks-user", password: "socks-pass"},
		{name: "SOCKS5 credentials without label", value: "socks5://dXNlcjpwYXNz@proxy.example:1080", scheme: SchemeSOCKS5, username: "user", password: "pass"},
		{name: "HTTP credentials without label", value: "http://dXNlcjpwYXNz@proxy.example:8080", scheme: SchemeHTTP, username: "user", password: "pass"},
		{name: "HTTP credentials", value: "http://dXNlcjpwYXNz@proxy.example:8080#label", scheme: SchemeHTTP, username: "user", password: "pass"},
		{name: "HTTPS credentials", value: "https://dXNlcjpwYXNz@proxy.example:8443", scheme: SchemeHTTPS, username: "user", password: "pass"},
		{name: "HTTPS credentials with label", value: "https://dXNlcjpwYXNz@proxy.example:8443#label", scheme: SchemeHTTPS, username: "user", password: "pass"},
		{name: "standard Base64 special character", value: "socks://dTo+@proxy.example:1080", scheme: SchemeSOCKS5, username: "u", password: ">"},
		{name: "escaped Base64 special character", value: "socks://dTo%2B@proxy.example:1080", scheme: SchemeSOCKS5, username: "u", password: ">"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := NormalizeURL(test.value)
			if err != nil {
				t.Fatal(err)
			}
			parsed, err := url.Parse(got)
			if err != nil || parsed.Scheme != test.scheme || parsed.User == nil {
				t.Fatalf("normalized URL = %q, %v", got, err)
			}
			password, ok := parsed.User.Password()
			if !ok || parsed.User.Username() != test.username || password != test.password || parsed.Fragment != "" {
				t.Fatalf("normalized credentials or label = %#v", parsed)
			}
		})
	}

	for _, test := range []struct{ input, want string }{
		{input: "socks://proxy.example:1080#no-auth", want: "socks5://proxy.example:1080"},
	} {
		got, err := NormalizeURL(test.input)
		if err != nil || got != test.want {
			t.Fatalf("NormalizeURL(%q) = %q, %v; want %q", test.input, got, err, test.want)
		}
	}
}

func TestRejectSOCKS5HAcrossProxyEntryPoints(t *testing.T) {
	for _, value := range []string{
		"socks5h://proxy.example:1080",
		"socks5h://user:secret@proxy.example:1080",
		"socks5h://dXNlcjpzZWNyZXQ=@proxy.example:1080",
		"socks5h://dXNlcjpzZWNyZXQ=@proxy.example:1080#label",
	} {
		t.Run(value, func(t *testing.T) {
			_, normalizeErr := NormalizeURL(value)
			_, policyErr := Normalize(Policy{Mode: ModeCustom, URL: value})
			_, resolveErr := Resolve(value, Policy{Mode: ModeInherit})
			_, environmentErr := ApplyEnvironment(nil, Policy{Mode: ModeCustom, URL: value})
			for _, err := range []error{normalizeErr, ValidateURL(value), policyErr, resolveErr, environmentErr} {
				if err == nil {
					t.Fatal("SOCKS5H was accepted")
				}
				if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "dXNlcjpzZWNyZXQ") {
					t.Fatal("proxy error exposed credentials")
				}
			}
		})
	}
}

func TestNormalizeProxyShareLinkErrorsAreSanitized(t *testing.T) {
	for _, value := range []string{
		"socks://not-base64@proxy.example:1080",
		"socks://dXNlcg@proxy.example:1080",
		"socks://OnBhc3M=@proxy.example:1080",
		"socks://dXNlcjo=@proxy.example:1080",
		"socks://dXNlcjpwYXNz@proxy.example:1080/path#label",
		"socks://dXNlcjpwYXNz@proxy.example:1080?query=value",
		"socks://dXNlcjpwYXNz@proxy.example:65536",
		"http://dXNlcjpwYXNz@proxy.example:8080/path#label",
		"socks5h://not-base64@proxy.example:1080#label",
	} {
		err := ValidateURL(value)
		if err == nil || strings.Contains(err.Error(), "dXNlcjpwYXNz") {
			t.Errorf("ValidateURL(%q) error = %v; want sanitized validation error", value, err)
		}
	}

	longCredentials := base64.RawURLEncoding.EncodeToString([]byte(strings.Repeat("u", maximumCredentialBytes+1) + ":pass"))
	if err := ValidateURL("socks://" + longCredentials + "@proxy.example:1080"); err == nil {
		t.Fatal("oversized SOCKS share credentials were accepted")
	}
	if err := ValidateURL("http://" + strings.Repeat("x", maximumURLBytes)); err == nil {
		t.Fatal("oversized proxy URL was accepted")
	}
}

func TestValidateModesAndConfiguredPolicy(t *testing.T) {
	for _, mode := range []Mode{ModeInherit, ModeSystem, ModeCustom, ModeDirect} {
		if err := ValidateMode(mode); err != nil {
			t.Errorf("ValidateMode(%q) error = %v", mode, err)
		}
	}
	if err := ValidateMode("automatic"); err == nil {
		t.Fatal("ValidateMode accepted an unknown mode")
	}
	if !(Policy{Mode: ModeCustom, URL: " http://proxy.example:8080 "}).Configured() {
		t.Fatal("Configured() returned false for a custom URL")
	}
	if (Policy{Mode: ModeCustom, URL: "  "}).Configured() {
		t.Fatal("Configured() returned true for an empty URL")
	}
}

func TestResolvePolicies(t *testing.T) {
	tests := []struct {
		name     string
		global   string
		override Policy
		want     Policy
	}{
		{name: "inherit with global", global: "http://global.example:8080", override: Policy{Mode: ModeInherit}, want: Policy{Mode: ModeCustom, URL: "http://global.example:8080"}},
		{name: "share link global is normalized", global: "socks://dXNlcjpwYXNz@global.example:1080#label", override: Policy{Mode: ModeInherit}, want: Policy{Mode: ModeCustom, URL: "socks5://user:pass@global.example:1080"}},
		{name: "inherit without global", override: Policy{Mode: ModeInherit}, want: Policy{Mode: ModeDirect}},
		{name: "system remains explicit", global: "http://global.example:8080", override: Policy{Mode: ModeSystem}, want: Policy{Mode: ModeSystem}},
		{name: "custom remains explicit", global: "http://global.example:8080", override: Policy{Mode: ModeCustom, URL: "http://target.example:8081"}, want: Policy{Mode: ModeCustom, URL: "http://target.example:8081"}},
		{name: "direct bypasses global", global: "http://global.example:8080", override: Policy{Mode: ModeDirect}, want: Policy{Mode: ModeDirect}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := Resolve(test.global, test.override)
			if err != nil {
				t.Fatalf("Resolve() error = %v", err)
			}
			if got != test.want {
				t.Fatalf("Resolve() = %#v, want %#v", got, test.want)
			}
		})
	}
}

func TestApplyEnvironmentPolicies(t *testing.T) {
	base := map[string]string{"HTTP_PROXY": "engine-proxy", "https_proxy": "engine-https-proxy", "NO_PROXY": "engine-bypass", "CUSTOM": "value"}
	tests := []struct {
		name    string
		policy  Policy
		windows bool
		want    map[string]string
		wantErr bool
	}{
		{
			name:   "system removes configured proxy overrides to inherit process environment",
			policy: Policy{Mode: ModeSystem},
			want:   map[string]string{"CUSTOM": "value"},
		},
		{
			name:   "direct clears proxy overrides",
			policy: Policy{Mode: ModeDirect},
			want: map[string]string{
				"HTTP_PROXY": "", "http_proxy": "", "HTTPS_PROXY": "", "https_proxy": "",
				"ALL_PROXY": "", "all_proxy": "", "FTP_PROXY": "", "ftp_proxy": "",
				"NO_PROXY": "engine-bypass", "CUSTOM": "value",
			},
		},
		{
			name:   "custom writes protocol-specific environment names",
			policy: Policy{Mode: ModeCustom, URL: "http://proxy.example:8080"},
			want: map[string]string{
				"HTTP_PROXY": "http://proxy.example:8080", "http_proxy": "http://proxy.example:8080",
				"HTTPS_PROXY": "http://proxy.example:8080", "https_proxy": "http://proxy.example:8080",
				"ALL_PROXY": "http://proxy.example:8080", "all_proxy": "http://proxy.example:8080",
				"FTP_PROXY": "http://proxy.example:8080", "ftp_proxy": "http://proxy.example:8080",
				"NO_PROXY": "engine-bypass", "CUSTOM": "value",
			},
		},
		{
			name:    "windows replaces case-insensitive proxy names",
			policy:  Policy{Mode: ModeCustom, URL: "http://proxy.example:8080"},
			windows: true,
			want: map[string]string{
				"HTTP_PROXY": "http://proxy.example:8080", "HTTPS_PROXY": "http://proxy.example:8080",
				"ALL_PROXY": "http://proxy.example:8080", "FTP_PROXY": "http://proxy.example:8080",
				"NO_PROXY": "engine-bypass", "CUSTOM": "value",
			},
		},
		{name: "inherit must be resolved first", policy: Policy{Mode: ModeInherit}, wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := applyEnvironmentForOS(base, test.policy, test.windows)
			if (err != nil) != test.wantErr {
				t.Fatalf("applyEnvironmentForOS() error = %v, wantErr %t", err, test.wantErr)
			}
			if err == nil && !reflect.DeepEqual(got, test.want) {
				t.Fatalf("applyEnvironmentForOS() = %#v, want %#v", got, test.want)
			}
		})
	}
	if !reflect.DeepEqual(base, map[string]string{"HTTP_PROXY": "engine-proxy", "https_proxy": "engine-https-proxy", "NO_PROXY": "engine-bypass", "CUSTOM": "value"}) {
		t.Fatalf("ApplyEnvironment mutated its input: %#v", base)
	}
}

func TestApplyEnvironmentPublicContract(t *testing.T) {
	got, err := ApplyEnvironment(map[string]string{"HTTP_PROXY": "old", "CUSTOM": "kept"}, Policy{Mode: ModeCustom, URL: "http://proxy.example:8080"})
	if err != nil {
		t.Fatalf("ApplyEnvironment() error = %v", err)
	}
	if got["HTTP_PROXY"] != "http://proxy.example:8080" || got["CUSTOM"] != "kept" {
		t.Fatalf("ApplyEnvironment() = %#v, want configured proxy and preserved caller variables", got)
	}
}
