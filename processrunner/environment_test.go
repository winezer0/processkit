package processrunner

import (
	"encoding/json"
	"os"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

const environmentProbeVariable = "PROCESSRUNNER_TEST_ENV_VALUE"

func TestEnvironmentReplacementHelper(t *testing.T) {
	if os.Args[len(os.Args)-1] != "processrunner-environment-probe" {
		return
	}
	value, present := os.LookupEnv(environmentProbeVariable)
	var environment []string
	if os.Args[len(os.Args)-2] == "replacement" {
		environment = os.Environ()
	}
	_ = json.NewEncoder(os.Stdout).Encode(struct {
		Value       string
		Present     bool
		Environment []string
	}{value, present, environment})
	os.Exit(0)
}

// These are real child processes (and the actual guardian on Linux/macOS), not
// just assertions about how a map is constructed.
func TestReplaceEnvironmentPreservesAbsenceAndEmpty(t *testing.T) {
	t.Setenv(environmentProbeVariable, "host-secret")
	for _, test := range []struct {
		name        string
		replace     bool
		environment map[string]string
		present     bool
		value       string
	}{
		{"inherit", false, nil, true, "host-secret"},
		{"replace nil", true, nil, false, ""},
		{"replace empty", true, map[string]string{}, false, ""},
		{"replace value", true, map[string]string{environmentProbeVariable: "task"}, true, "task"},
		{"replace present empty", true, map[string]string{environmentProbeVariable: ""}, true, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			mode := "inherit"
			if test.replace {
				mode = "replacement"
			}
			if runtime.GOOS == "windows" && test.replace && len(test.environment) != 0 {
				test.environment["sYsTeMrOoT"] = os.Getenv("SystemRoot")
			}
			invocation := Invocation{Binary: os.Args[0], Args: []string{"-test.run=^TestEnvironmentReplacementHelper$", mode, "processrunner-environment-probe"}, Environment: test.environment, ReplaceEnvironment: test.replace}
			result, err := Run(t.Context(), invocation, RunOptions{})
			if runtime.GOOS == "windows" && test.replace && len(test.environment) == 0 {
				if err == nil || !strings.Contains(err.Error(), "SYSTEMROOT") {
					t.Fatal("replacement without SYSTEMROOT silently inherited it")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var observed struct {
				Value       string
				Present     bool
				Environment []string
			}
			if err := json.Unmarshal(result.Output, &observed); err != nil {
				t.Fatal(err)
			}
			if observed.Present != test.present || observed.Value != test.value {
				t.Fatal("child did not preserve variable absence/value")
			}
			if test.replace {
				actual, err := ParseEnvironment(observed.Environment)
				if err != nil {
					t.Fatal(err)
				}
				want, _ := ParseEnvironment(environmentEntries(test.environment))
				if !reflect.DeepEqual(actual, want) {
					t.Fatal("child environment differs from the explicit replacement")
				}
			}
		})
	}
}

func TestValidateReplacementEnvironment(t *testing.T) {
	for _, test := range []struct {
		name             string
		environment      map[string]string
		invalidOnWindows bool
	}{
		{"missing", nil, true},
		{"empty", map[string]string{"SYSTEMROOT": ""}, true},
		{"mixed case", map[string]string{"sYsTeMrOoT": "explicit"}, false},
		{"aliases", map[string]string{"SYSTEMROOT": "explicit", "SystemRoot": "other"}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := ValidateEnvironment(test.environment, true)
			if (err != nil) != (runtime.GOOS == "windows" && test.invalidOnWindows) {
				t.Fatalf("replacement validation: %v", err)
			}
			if err := ValidateEnvironment(test.environment, false); err != nil {
				t.Fatalf("changed inheritance compatibility: %v", err)
			}
		})
	}
}

func TestEnvironmentMapOverridesInheritedValues(t *testing.T) {
	t.Setenv(environmentProbeVariable, "inherited")
	for _, test := range []struct {
		name  string
		value string
		want  string
	}{
		{name: "replace", value: "configured", want: "configured"},
		{name: "empty value", value: "", want: ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			invocation := helperInvocation("environment")
			invocation.Environment[environmentProbeVariable] = test.value
			result, err := Run(t.Context(), invocation, RunOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if got := string(result.Output); got != test.want {
				t.Fatalf("environment value = %q, want %q", got, test.want)
			}
		})
	}
}

func TestMergeEnvironmentUsesPlatformNameComparison(t *testing.T) {
	got := mergeEnvironment([]string{"Path=inherited"}, map[string]string{"PATH": "configured"})
	if runtime.GOOS == "windows" {
		if len(got) != 1 || got[0] != "PATH=configured" {
			t.Fatalf("merged environment = %#v, want one case-insensitive override", got)
		}
		return
	}
	if len(got) != 2 || got[0] != "Path=inherited" || got[1] != "PATH=configured" {
		t.Fatalf("merged environment = %#v, want distinct case-sensitive variables", got)
	}
}

func TestStartRejectsInvalidEnvironmentMap(t *testing.T) {
	for _, test := range []struct {
		name  string
		key   string
		value string
	}{
		{name: "empty name", key: "", value: "value"},
		{name: "equals in name", key: "BAD=NAME", value: "value"},
		{name: "nul in name", key: "BAD\x00NAME", value: "value"},
		{name: "nul in value", key: "NAME", value: "bad\x00value"},
	} {
		t.Run(test.name, func(t *testing.T) {
			invocation := helperInvocation("output")
			invocation.Environment[test.key] = test.value
			if handle, err := Start(t.Context(), invocation, RunOptions{}); err == nil || handle != nil {
				t.Fatalf("Start() = %v, %v; want invalid environment error", handle, err)
			}
		})
	}
}
