//go:build windows

package processrunner

import (
	"errors"
	"os/exec"
	"testing"

	"golang.org/x/sys/windows"
)

// TestWindowsJobRollback verifies fail-closed setup without starting an unmanaged child.
func TestWindowsJobRollback(t *testing.T) {
	failure := errors.New("injected job setup failure")
	t.Run("create", func(t *testing.T) {
		tree, err := newWindowsTree(func() (windows.Handle, error) { return 0, failure }, configureWindowsJob)
		if tree != nil || !errors.Is(err, failure) {
			t.Fatalf("tree=%v err=%v", tree, err)
		}
	})
	t.Run("configure closes job", func(t *testing.T) {
		var job windows.Handle
		tree, err := newWindowsTree(func() (windows.Handle, error) {
			var err error
			job, err = windows.CreateJobObject(nil, nil)
			return job, err
		}, func(windows.Handle) error { return failure })
		if tree != nil || !errors.Is(err, failure) {
			t.Fatalf("tree=%v err=%v", tree, err)
		}
		if err := windows.TerminateJobObject(job, 1); !errors.Is(err, windows.ERROR_INVALID_HANDLE) {
			t.Fatalf("job remained open: %v", err)
		}
	})
	t.Run("invalid job cannot launch", func(t *testing.T) {
		tree := &processTree{job: windows.InvalidHandle}
		command := exec.Command("cmd.exe", "/c", "exit", "0")
		pipes, err := newCommandOutput(command)
		if err != nil {
			t.Fatal(err)
		}
		defer pipes.closeFiles()
		if err := tree.start(command); err == nil || command.Process != nil {
			t.Fatalf("unowned command launched: %v", err)
		}
	})
}
