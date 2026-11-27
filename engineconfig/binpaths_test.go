package engineconfig

import (
	"runtime"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestForSelectsConfiguredOSArchitecture(t *testing.T) {
	paths := BinaryPaths{
		"windows_amd64": "win",
		"linux_amd64":   "linux",
		"darwin_amd64":  "darwin",
		"freebsd_arm64": "future",
	}
	tests := []struct {
		goos, goarch, wantPath, wantKey string
	}{
		{"windows", "amd64", "win", "windows_amd64"},
		{" Windows ", "AMD64", "win", "windows_amd64"},
		{"linux", "amd64", "linux", "linux_amd64"},
		{"darwin", "amd64", "darwin", "darwin_amd64"},
		{"freebsd", "arm64", "future", "freebsd_arm64"},
		{"linux", "arm64", "", "linux_arm64"},
	}
	for _, test := range tests {
		gotPath, gotKey := paths.For(test.goos, test.goarch)
		if gotPath != test.wantPath || gotKey != test.wantKey {
			t.Errorf("For(%q, %q) = (%q, %q), want (%q, %q)", test.goos, test.goarch, gotPath, gotKey, test.wantPath, test.wantKey)
		}
	}
}

func TestCurrentSelectsRuntimePlatform(t *testing.T) {
	key := runtime.GOOS + "_" + runtime.GOARCH
	path, gotKey := BinaryPaths{key: "current-binary"}.Current()
	if path != "current-binary" || gotKey != key {
		t.Fatalf("Current() = (%q, %q), want (%q, %q)", path, gotKey, "current-binary", key)
	}
}

func TestPathsNormalizeTrimsValuesAndPreservesFutureKeys(t *testing.T) {
	paths := BinaryPaths{"windows_amd64": "  ./nuclei.exe  ", "freebsd_arm64": " ./future "}
	normalized := paths.Normalize()
	if normalized["windows_amd64"] != "./nuclei.exe" || normalized["freebsd_arm64"] != "./future" {
		t.Fatalf("Normalize() = %#v", normalized)
	}
	if paths["windows_amd64"] != "  ./nuclei.exe  " {
		t.Fatalf("Normalize() mutated original paths: %#v", paths)
	}
}

func TestBinaryPathsValidateGenericPlatformKeys(t *testing.T) {
	if err := (BinaryPaths{"windows_amd64": "win", "freebsd_arm64": "future"}).Validate(); err != nil {
		t.Fatalf("Validate(valid platforms) error = %v", err)
	}
	err := (BinaryPaths{"Windows_AMD64": "win", "linux-amd64": "linux", "_arm64": "bad", "a__c": "bad"}).Validate()
	if err == nil {
		t.Fatal("Validate(invalid platforms) error = nil")
	}
	for _, key := range []string{"binary_path.Windows_AMD64", "binary_path.linux-amd64", "binary_path._arm64", "binary_path.a__c"} {
		if !strings.Contains(err.Error(), key) {
			t.Errorf("Validate() error %q does not identify %q", err, key)
		}
	}
}

func TestBinaryPathsValidateRejectsEmptyConfiguredPath(t *testing.T) {
	err := (BinaryPaths{"linux_amd64": "  "}).Validate()
	if err == nil || !strings.Contains(err.Error(), "binary_path.linux_amd64") || !strings.Contains(err.Error(), "must not be empty") {
		t.Fatalf("Validate() error = %v, want empty linux_amd64 path error", err)
	}
}

func TestBinaryPathsUnmarshalPreservesLegacyAndStructuredEntries(t *testing.T) {
	var config struct {
		BinaryPaths BinaryPaths `yaml:"binary_path"`
	}
	content := `binary_path:
  windows_amd64: ./third/tool.exe
  linux_amd64:
    program: ./third/tool
    download: https://downloads.example.test/tool.tar.gz
    checksum: sha256:https://downloads.example.test/tool.tar.gz.sha256
    ziptype: auto
    version_args: ["--version", "--short"]
    version_regex: 'v?[0-9]+(\.[0-9]+)+'
`
	if err := yaml.Unmarshal([]byte(content), &config); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}
	if got := config.BinaryPaths["windows_amd64"]; got != "./third/tool.exe" {
		t.Fatalf("legacy path value = %#v", got)
	}
	entry, key, err := config.BinaryPaths.ForEntry("linux", "amd64")
	if err != nil {
		t.Fatalf("ForEntry() error = %v", err)
	}
	if key != "linux_amd64" || entry.Program() != "./third/tool" || entry.Download() != "https://downloads.example.test/tool.tar.gz" || entry.ZipType() != "auto" || entry.VersionRegex() != `v?[0-9]+(\.[0-9]+)+` {
		t.Fatalf("structured entry = %#v, key = %q", entry, key)
	}
	if got := entry.VersionArgs(); len(got) != 2 || got[0] != "--version" || got[1] != "--short" {
		t.Fatalf("VersionArgs() = %#v", got)
	}
	if got := entry.Checksum(); got != "sha256:https://downloads.example.test/tool.tar.gz.sha256" {
		t.Fatalf("Checksum() = %q", got)
	}
	if err := config.BinaryPaths.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
}

func TestBinaryPathsUnmarshalAllowsNullOptionalVersionArgs(t *testing.T) {
	var config struct {
		BinaryPaths BinaryPaths `yaml:"binary_path"`
	}
	content := "binary_path:\n  linux_amd64:\n    program: ./third/tool\n    version_args: null\n"
	if err := yaml.Unmarshal([]byte(content), &config); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}
	entry, _, err := config.BinaryPaths.ForEntry("linux", "amd64")
	if err != nil {
		t.Fatalf("ForEntry() error = %v", err)
	}
	if got := entry.VersionArgs(); len(got) != 0 {
		t.Fatalf("VersionArgs() = %#v, want empty", got)
	}
	if err := config.BinaryPaths.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
}

func TestBinaryPathsValidateAcceptsGitHubLatestPatternURL(t *testing.T) {
	paths := BinaryPaths{
		"linux_amd64": BinaryEntry{
			binaryProgramKey:  "./third/tool",
			binaryDownloadKey: "https://github.com/winezer0/murphysec/releases/latest?pattern=murphysec_*_linux_amd64.tar.gz",
		},
	}
	if err := paths.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
}

func TestBinaryPathsUnmarshalRejectsMalformedStructuredEntries(t *testing.T) {
	for _, test := range []struct {
		name, entry, want string
	}{
		{"missing program", "download: https://downloads.example.test/tool.zip", "binary_path.linux_amd64.program"},
		{"unknown field", "program: ./tool\nverion_regex: '.*'", "binary_path.linux_amd64.verion_regex"},
		{"invalid URL", "program: ./tool\ndownload: file:///tmp/tool.zip", "binary_path.linux_amd64.download"},
		{"non-string checksum", "program: ./tool\nchecksum: 123", "binary_path.linux_amd64.checksum"},
		{"NUL checksum", "program: ./tool\nchecksum: \"sha256:abc\\0def\"", "binary_path.linux_amd64.checksum"},
		{"invalid regex", "program: ./tool\nversion_regex: '['", "binary_path.linux_amd64.version_regex"},
		{"non-string argument", "program: ./tool\nversion_args: [1]", "binary_path.linux_amd64.version_args"},
	} {
		t.Run(test.name, func(t *testing.T) {
			content := "binary_path:\n  linux_amd64:\n    " + strings.ReplaceAll(test.entry, "\n", "\n    ") + "\n"
			var config struct {
				BinaryPaths BinaryPaths `yaml:"binary_path"`
			}
			if err := yaml.Unmarshal([]byte(content), &config); err != nil {
				if !strings.Contains(err.Error(), test.want) {
					t.Fatalf("Unmarshal() error = %v, want field %q", err, test.want)
				}
				return
			}
			err := config.BinaryPaths.Validate()
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("Validate() error = %v, want field %q", err, test.want)
			}
		})
	}
}

func TestBinaryEntryVersionArgsAreReturnedWithoutShellSplitting(t *testing.T) {
	argument := `--version; $(touch marker)`
	entry := BinaryEntry{binaryProgramKey: "./tool", binaryVersionArgsKey: []string{argument}}
	got := entry.VersionArgs()
	if len(got) != 1 || got[0] != argument {
		t.Fatalf("VersionArgs() = %#v, want one literal argument", got)
	}
}
