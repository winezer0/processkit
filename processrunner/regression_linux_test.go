//go:build linux

package processrunner

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestGuardianEnvironmentDoesNotLeakPayload verifies private ownership metadata stays private.
func TestGuardianEnvironmentDoesNotLeakPayload(t *testing.T) {
	t.Setenv(guardianPayloadEnvironment, "private guardian payload")
	environment := guardianEnvironment(Invocation{Environment: map[string]string{"GUARDIAN_TEST": "complete=value"}})
	var found bool
	for _, entry := range environment {
		if strings.HasPrefix(entry, guardianPayloadEnvironment+"=") {
			t.Fatal("private guardian payload reached child environment")
		}
		found = found || entry == "GUARDIAN_TEST=complete=value"
	}
	if !found {
		t.Fatal("effective child environment override lost")
	}
}

// TestGuardianOwnershipBranches exercises native cleanup and startup failures in-process.
func TestGuardianOwnershipBranches(t *testing.T) {
	for _, scenario := range []struct {
		name, script              string
		parentGone, statusFailure bool
		want                      int
	}{
		{"success", "exit 0", false, false, 0},
		{"failed exit", "exit 7", false, false, 7},
		{"owner gone", "exec sleep 60", true, false, 1},
		{"status failure", "exec sleep 60", false, true, 1},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			control, owner, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer control.Close()
			defer owner.Close()
			statusReader, statusWriter, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer statusReader.Close()
			defer statusWriter.Close()
			if scenario.parentGone {
				if err := owner.Close(); err != nil {
					t.Fatal(err)
				}
			}
			if scenario.statusFailure {
				if err := statusWriter.Close(); err != nil {
					t.Fatal(err)
				}
			}
			code := executeGuardian(Invocation{Binary: "/bin/sh", Args: []string{"-c", scenario.script}},
				guardianPipes{control: control, status: statusWriter})
			if code != scenario.want {
				t.Fatalf("guardian exit=%d, want %d", code, scenario.want)
			}
			if !scenario.statusFailure {
				var status guardianStatus
				if err := json.NewDecoder(statusReader).Decode(&status); err != nil {
					t.Fatal(err)
				}
				if status.ProcessGroupID <= 0 || status.Error != "" {
					t.Fatalf("startup status=%+v", status)
				}
				if err := syscall.Kill(-status.ProcessGroupID, 0); !errors.Is(err, syscall.ESRCH) {
					t.Fatalf("process group still observable after guardian returned: %v", err)
				}
			}
		})
	}
	if code := guardianExitCode(nil); code != 0 {
		t.Fatalf("successful exit=%d", code)
	}
	if code := guardianExitCode(errors.New("failed wait")); code != 1 {
		t.Fatalf("failed wait exit=%d", code)
	}
}

// TestRegressionSignalExitPreservesStatus requires the target's signal status,
// rather than a synthetic guardian exit code, to survive the execution boundary.
func TestRegressionSignalExitPreservesStatus(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	result, err := Run(ctx, Invocation{Binary: "/bin/sh", Args: []string{"-c", "kill -TERM $$"}}, RunOptions{})
	var exitError *exec.ExitError
	if !errors.As(err, &exitError) {
		t.Fatalf("want signal ExitError, got %v", err)
	}
	status, ok := exitError.Sys().(syscall.WaitStatus)
	if !ok || !status.Signaled() || status.Signal() != syscall.SIGTERM || result.ExitCode != -1 {
		t.Errorf("target signal lost: state=%s exit=%d status=%v error=%v; want SIGTERM and exit=-1", result.State, result.ExitCode, status, err)
	}
}
