package processrunner

import (
	"fmt"
	"runtime"
	"sort"
	"strings"
)

// ParseEnvironment validates KEY=VALUE overrides with platform name comparison.
func ParseEnvironment(entries []string) (map[string]string, error) {
	values := make(map[string]string, len(entries))
	for _, entry := range entries {
		name, value, ok := strings.Cut(entry, "=")
		if !ok {
			return nil, fmt.Errorf("invalid process environment variable %q", name)
		}
		if runtime.GOOS == "windows" {
			name = strings.ToUpper(name)
		}
		values[name] = value
	}
	if err := validateEnvironment(values); err != nil {
		return nil, err
	}
	return values, nil
}

func cloneStringMap(values map[string]string) map[string]string {
	if len(values) == 0 {
		return nil
	}
	copy := make(map[string]string, len(values))
	for name, value := range values {
		copy[name] = value
	}
	return copy
}

func validateEnvironment(environment map[string]string) error {
	for name, value := range environment {
		if name == "" || strings.ContainsAny(name, "=\x00") || strings.ContainsRune(value, '\x00') {
			return fmt.Errorf("invalid process environment variable %q", name)
		}
	}
	return nil
}

// ValidateEnvironment validates a child's environment policy before execution.
// A Windows replacement must explicitly supply a nonempty SYSTEMROOT (case
// insensitive), otherwise os/exec would silently copy it from the parent.
// Case aliases are rejected in Windows replacements to avoid ambiguous values.
// An inherited environment retains the existing override behavior.
func ValidateEnvironment(environment map[string]string, replace bool) error {
	if err := validateEnvironment(environment); err != nil {
		return err
	}
	if !replace || runtime.GOOS != "windows" {
		return nil
	}
	seen := make(map[string]bool, len(environment))
	root := false
	for name, value := range environment {
		key := strings.ToUpper(name)
		if seen[key] {
			return fmt.Errorf("duplicate replacement environment variable %q", key)
		}
		seen[key] = true
		if key == "SYSTEMROOT" {
			root = value != ""
		}
	}
	if !root {
		return fmt.Errorf("replacement environment requires an explicit nonempty SYSTEMROOT on Windows")
	}
	return nil
}

func environmentEntries(environment map[string]string) []string {
	names := sortedEnvironmentNames(environment)
	entries := make([]string, 0, len(names))
	for _, name := range names {
		entries = append(entries, name+"="+environment[name])
	}
	return entries
}

// Return a non-nil slice even for an empty replacement: exec.Cmd treats nil as
// inheritance. Guardians use this same policy after decoding the invocation.
func invocationEnvironment(inherited []string, invocation Invocation) []string {
	if invocation.ReplaceEnvironment {
		return environmentEntries(invocation.Environment)
	}
	return mergeEnvironment(inherited, invocation.Environment)
}

func sortedEnvironmentNames(environment map[string]string) []string {
	names := make([]string, 0, len(environment))
	for name := range environment {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func mergeEnvironment(base []string, overrides map[string]string) []string {
	entries := environmentEntries(overrides)
	merged := make([]string, 0, len(base)+len(entries))
	indices := make(map[string]int, len(base)+len(entries))
	appendEntry := func(entry string) {
		name, ok := environmentEntryName(entry)
		if !ok {
			merged = append(merged, entry)
			return
		}
		key := name
		if runtime.GOOS == "windows" {
			key = strings.ToUpper(key)
		}
		if index, exists := indices[key]; exists {
			merged[index] = entry
			return
		}
		indices[key] = len(merged)
		merged = append(merged, entry)
	}
	for _, entry := range base {
		appendEntry(entry)
	}
	for _, entry := range entries {
		appendEntry(entry)
	}
	return merged
}

func environmentEntryName(entry string) (string, bool) {
	start := 0
	if strings.HasPrefix(entry, "=") {
		start = 1
	}
	separator := strings.IndexByte(entry[start:], '=')
	if separator < 0 {
		return "", false
	}
	return entry[:start+separator], true
}
