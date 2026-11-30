package processrunner

import (
	"context"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
)

const versionLabelCharacters = 20
const commonVersionSuffixPattern = `(([-.][0-9A-Za-z]+([-.][0-9A-Za-z]+)*|(alpha|beta|preview|pre|rc|dev|post|rev|a|b)[0-9A-Za-z.-]*)?(\+[0-9A-Za-z]+([-.][0-9A-Za-z]+)*)?)`

var (
	versionANSI          = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)
	versionLabelPattern  = regexp.MustCompile(`(?i)\b(version|release|ver)\b[[:space:]:="'=\x60#-]*((go|v)?[0-9]+(\.[0-9]+){0,3}` + commonVersionSuffixPattern + `)\b`)
	commonVersionPattern = regexp.MustCompile(`(?i)\b((go|v)?[0-9]+(\.[0-9]+){1,3}` + commonVersionSuffixPattern + `)\b`)
)

// Tool identifies a configured executable and its read-only version command.
type Tool struct {
	Name, Binary string
	VersionArgs  []string
	VersionRegex string
}

// ToolHealth reports actual executable readiness without exposing filesystem paths or arguments.
type ToolHealth struct {
	Name    string `json:"name"`
	Ready   bool   `json:"ready"`
	Version string `json:"version"`
	Error   string `json:"error"`
}

// CheckTools performs bounded version checks in parallel through the common process runner.
func CheckTools(ctx context.Context, tools []Tool) []ToolHealth {
	results := make([]ToolHealth, len(tools))
	var wait sync.WaitGroup
	for index, tool := range tools {
		wait.Add(1)
		go func(index int, tool Tool) { defer wait.Done(); results[index] = checkTool(ctx, tool) }(index, tool)
	}
	wait.Wait()
	return results
}

// checkTool validates executable lookup and version execution within three seconds.
func checkTool(ctx context.Context, tool Tool) ToolHealth {
	health := ToolHealth{Name: tool.Name}
	versionRegex, err := compileVersionRegex(tool.VersionRegex)
	if err != nil {
		health.Error = "version check configuration is invalid"
		return health
	}
	path, err := exec.LookPath(tool.Binary)
	if err != nil {
		health.Error = "executable is missing or not executable"
		return health
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	handle, err := start(ctx, invocationConfig{Invocation: Invocation{Name: tool.Name, Binary: path, Args: tool.VersionArgs, CaptureBytes: 4096}}, RunOptions{}, false)
	if err != nil {
		health.Error = "version check failed or timed out"
		return health
	}
	result, err := handle.Wait(context.Background())
	if err != nil {
		health.Error = "version check failed or timed out"
		return health
	}
	health.Ready = true
	health.Version = extractVersion(result.Output, versionRegex)
	return health
}

func compileVersionRegex(pattern string) (*regexp.Regexp, error) {
	if strings.TrimSpace(pattern) == "" {
		return nil, nil
	}
	return regexp.Compile(pattern)
}

func extractVersion(output []byte, pattern *regexp.Regexp) string {
	value := versionANSI.ReplaceAllString(string(output), "")
	value = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ").Replace(value)
	value = strings.TrimSpace(value)
	if pattern != nil {
		value = pattern.FindString(value)
	} else {
		value = extractCommonVersion(value)
	}
	runes := []rune(value)
	if len(runes) > versionLabelCharacters {
		return string(runes[:versionLabelCharacters])
	}
	return value
}

func extractCommonVersion(value string) string {
	// Prefer explicit labels so build dates do not mask the tool version.
	if match := versionLabelPattern.FindStringSubmatch(value); len(match) > 2 {
		return match[2]
	}
	if match := commonVersionPattern.FindStringSubmatch(value); len(match) > 1 {
		return match[1]
	}
	return value
}
