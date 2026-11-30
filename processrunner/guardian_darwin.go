//go:build darwin

package processrunner

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

const (
	darwinGuardianArgument = "--processrunner-internal-darwin-guardian"
	darwinGuardianPayload  = "PROCESSRUNNER_INTERNAL_DARWIN_INVOCATION"
	darwinGuardianGrace    = 2 * time.Second
)

type darwinGuardianStatus struct {
	ProcessGroupID int    `json:"process_group_id"`
	Error          string `json:"error,omitempty"`
}

func init() {
	if len(os.Args) > 1 && os.Args[1] == darwinGuardianArgument {
		os.Exit(runDarwinGuardian())
	}
}

func runDarwinGuardian() int {
	control, status := os.NewFile(3, "guardian-control"), os.NewFile(4, "guardian-status")
	defer control.Close()
	defer status.Close()
	payload, err := base64.StdEncoding.DecodeString(os.Getenv(darwinGuardianPayload))
	if err != nil {
		writeDarwinGuardianStatus(status, darwinGuardianStatus{Error: "decode guardian invocation: " + err.Error()})
		return 1
	}
	var invocation Invocation
	if err := json.Unmarshal(payload, &invocation); err != nil {
		writeDarwinGuardianStatus(status, darwinGuardianStatus{Error: "parse guardian invocation: " + err.Error()})
		return 1
	}
	return executeDarwinGuardian(invocation, control, status)
}

func executeDarwinGuardian(inv Invocation, control, status *os.File) int {
	command := exec.Command(inv.Binary, inv.Args...)
	command.Dir, command.Env = inv.Directory, darwinGuardianEnvironment(inv)
	command.Stdin, command.Stdout, command.Stderr = os.Stdin, os.Stdout, os.Stderr
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := command.Start(); err != nil {
		writeDarwinGuardianStatus(status, darwinGuardianStatus{Error: "start command process: " + err.Error()})
		return 1
	}
	groupID := command.Process.Pid
	if err := json.NewEncoder(status).Encode(darwinGuardianStatus{ProcessGroupID: groupID}); err != nil {
		_ = syscall.Kill(-groupID, syscall.SIGKILL)
		_ = command.Wait()
		return 1
	}
	_ = status.Close()
	ownerGone := make(chan struct{}, 1)
	go func() { _, _ = io.Copy(io.Discard, control); ownerGone <- struct{}{} }()
	processDone := make(chan error, 1)
	go func() { processDone <- command.Wait() }()
	select {
	case <-ownerGone:
		_ = syscall.Kill(-groupID, syscall.SIGTERM)
		select {
		case <-processDone:
		case <-time.After(darwinGuardianGrace):
		}
		_ = syscall.Kill(-groupID, syscall.SIGKILL)
		return 1
	case err := <-processDone:
		// A successful direct-process wait releases its PID; use the known group while
		// it is still owned by this guardian and immediately clean remaining members.
		_, _ = stopProcessGroup(groupID)
		return darwinGuardianExitCode(err)
	}
}

func darwinGuardianEnvironment(inv Invocation) []string {
	filtered := make([]string, 0, len(os.Environ()))
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, darwinGuardianPayload+"=") {
			filtered = append(filtered, entry)
		}
	}
	return mergeEnvironment(filtered, inv.Environment)
}

func writeDarwinGuardianStatus(file *os.File, status darwinGuardianStatus) {
	_ = json.NewEncoder(file).Encode(status)
}

func darwinGuardianExitCode(err error) int {
	if err == nil {
		return 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		if status, ok := exitErr.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			sig := status.Signal()
			signal.Reset(sig)
			_ = syscall.Kill(os.Getpid(), sig)
			time.Sleep(time.Second)
			return 128 + int(sig)
		}
		if code := exitErr.ExitCode(); code > 0 && code < 256 {
			return code
		}
	}
	return 1
}
