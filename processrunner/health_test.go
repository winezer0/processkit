package processrunner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestCheckTools checks stable ordering, bounded version output, and safe failures.
func TestCheckTools(t *testing.T) {
	for _, test := range []struct {
		mode             string
		ready            bool
		version, failure string
	}{
		{"output", true, "", ""},
		{"failed", false, "", "version check failed or timed out"},
	} {
		t.Run(test.mode, func(t *testing.T) {
			t.Setenv("PROCESSRUNNER_TEST_HELPER", test.mode)
			results := CheckTools(context.Background(), []Tool{
				{Name: "helper", Binary: os.Args[0], VersionArgs: []string{"-test.run=TestProcessHelper$"}},
				{Name: "missing", Binary: filepath.Join(t.TempDir(), "missing")},
			})
			if len(results) != 2 || results[0].Name != "helper" || results[0].Ready != test.ready || results[0].Error != test.failure {
				t.Fatalf("health=%#v", results)
			}
			if test.ready && results[0].Version != "hello stdouthello st" && results[0].Version != "hello stderrhello st" {
				t.Fatalf("version=%q", results[0].Version)
			}
			if results[1] != (ToolHealth{Name: "missing", Error: "executable is missing or not executable"}) {
				t.Fatalf("missing=%#v", results[1])
			}
		})
	}
	if results := CheckTools(context.Background(), nil); len(results) != 0 {
		t.Fatal(results)
	}
}

func TestExtractVersionOutput(t *testing.T) {
	for _, test := range []struct {
		name, output, pattern, want string
	}{
		{"version label extraction", " \x1b[31mversion v3.20.18\x1b[0m\r\n", "", "v3.20.18"},
		{"OSV output prefers labeled version", "build date 2026.11.28\nosv-scanner version: 2.7.0\nosv-scalibr version: 0.5.3", "", "2.7.0"},
		{"version with prerelease and build metadata", "Tool version: v3.2.1-rc.1+build.4", "", "v3.2.1-rc.1+build.4"},
		{"PEP 440 prerelease", "Python version: 3.13.0rc1", "", "3.13.0rc1"},
		{"development release", "Tool version 2.4.0.dev2", "", "2.4.0.dev2"},
		{"uppercase prefix", "Tool release V2.4.0", "", "V2.4.0"},
		{"two components", "Tool release 2.7", "", "2.7"},
		{"four components", "Tool build 3.4.5.6", "", "3.4.5.6"},
		{"Go version prefix", "go version go1.25.5 windows/amd64", "", "go1.25.5"},
		{"raw output fallback", "version unavailable", "", "version unavailable"},
		{"regex match", "MurphySec version v3.20.18\nbuild 42", `v?[0-9]+(\.[0-9]+)+`, "v3.20.18"},
		{"regex no match", "version unknown", `v?[0-9]+(\.[0-9]+)+`, ""},
		{"unicode truncation", strings.Repeat("版本", 11), "", strings.Repeat("版本", 10)},
	} {
		t.Run(test.name, func(t *testing.T) {
			pattern, err := compileVersionRegex(test.pattern)
			if err != nil {
				t.Fatalf("compileVersionRegex() error = %v", err)
			}
			if got := extractVersion([]byte(test.output), pattern); got != test.want {
				t.Fatalf("extractVersion() = %q, want %q", got, test.want)
			}
		})
	}
	if _, err := compileVersionRegex("["); err == nil {
		t.Fatal("compileVersionRegex() accepted an invalid expression")
	}
}
