//go:build windows

package processrunner

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const processExitCode = 1

const (
	createWindowsJobMessage    = "create Windows job object: %w"
	configureWindowsJobMessage = "configure Windows job object: %w"
	openCommandProcessMessage  = "open command process: %w"
	queryWindowsJobMessage     = "query Windows job processes: %w"
	activeWindowsJobMessage    = "Windows job still owns %d active processes"
)

// jobAccounting matches JOBOBJECT_BASIC_ACCOUNTING_INFORMATION in the Windows ABI.
type jobAccounting struct {
	TotalUserTime             int64
	TotalKernelTime           int64
	ThisPeriodTotalUserTime   int64
	ThisPeriodTotalKernelTime int64
	TotalPageFaultCount       uint32
	TotalProcesses            uint32
	ActiveProcesses           uint32
	TotalTerminatedProcesses  uint32
}

type processTree struct {
	job        windows.Handle
	exited     chan struct{}
	exitErr    error
	hideWindow bool
}

// newProcessTree prepares a kill-on-close job before the command can execute.
func newProcessTree(command *exec.Cmd, _ Invocation) (*processTree, error) {
	return newWindowsTree(func() (windows.Handle, error) { return windows.CreateJobObject(nil, nil) }, configureWindowsJob)
}

// newWindowsTree rolls back job creation or configuration errors without a child.
func newWindowsTree(create func() (windows.Handle, error), configure func(windows.Handle) error) (*processTree, error) {
	job, err := create()
	if err != nil {
		return nil, fmt.Errorf(createWindowsJobMessage, err)
	}
	if err := configure(job); err != nil {
		return nil, errors.Join(err, windows.CloseHandle(job))
	}
	return &processTree{job: job}, nil
}

// configureWindowsJob enforces fail-closed, noninherited kill-on-close ownership.
func configureWindowsJob(job windows.Handle) error {
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{
		BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{
			LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE,
		},
	}
	_, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&limits)),
		uint32(unsafe.Sizeof(limits)),
	)
	if err != nil {
		return fmt.Errorf(configureWindowsJobMessage, err)
	}
	return nil
}

// attach observes the process already assigned to its job during native creation.
func (tree *processTree) attach(command *exec.Cmd) error {
	process, err := windows.OpenProcess(
		windows.SYNCHRONIZE,
		false,
		uint32(command.Process.Pid),
	)
	if err != nil {
		return fmt.Errorf(openCommandProcessMessage, err)
	}
	owned := true
	defer func() {
		if owned {
			_ = windows.CloseHandle(process)
		}
	}()
	// Observe kernel process exit independently of exec.Wait's pipe draining.
	// Descendants may retain stdout/stderr, so waiting for Wait first deadlocks cleanup.
	tree.exited = make(chan struct{})
	owned = false
	go func() {
		defer close(tree.exited)
		_, err := windows.WaitForSingleObject(process, windows.INFINITE)
		tree.exitErr = errors.Join(err, tree.terminate(command), windows.CloseHandle(process))
	}()
	return nil
}

// terminate kills every process that remains in the owned job.
func (tree *processTree) terminate(*exec.Cmd) error {
	return windows.TerminateJobObject(tree.job, processExitCode)
}

// cleanup stops descendants retained in the job after the direct command exits.
func (tree *processTree) cleanup(command *exec.Cmd) error {
	if tree.exited != nil {
		select {
		case <-tree.exited:
		case <-time.After(processForceTimeout):
			return ErrExitUnconfirmed
		}
		return errors.Join(tree.exitErr, tree.waitEmpty())
	}
	return errors.Join(tree.terminate(command), tree.waitEmpty())
}

// waitEmpty confirms that all owned processes exited before releasing the job.
func (tree *processTree) waitEmpty() error {
	deadline := time.Now().Add(processForceTimeout)
	for {
		var accounting jobAccounting
		err := windows.QueryInformationJobObject(tree.job, windows.JobObjectBasicAccountingInformation,
			uintptr(unsafe.Pointer(&accounting)), uint32(unsafe.Sizeof(accounting)), nil)
		if err != nil {
			return fmt.Errorf(queryWindowsJobMessage, err)
		}
		if accounting.ActiveProcesses == 0 {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf(activeWindowsJobMessage, accounting.ActiveProcesses)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// forceTerminate kills the job and also the direct process if job assignment failed.
func (tree *processTree) forceTerminate(command *exec.Cmd) error {
	jobErr := tree.terminate(command)
	processErr := command.Process.Kill()
	if errors.Is(processErr, os.ErrProcessDone) || (jobErr == nil && errors.Is(processErr, windows.ERROR_ACCESS_DENIED)) {
		processErr = nil
	}
	return errors.Join(jobErr, processErr)
}

// close releases the job handle and its kill-on-close ownership.
func (tree *processTree) close() error {
	if tree.exited != nil {
		select {
		case <-tree.exited:
		case <-time.After(processForceTimeout):
			return errors.Join(ErrExitUnconfirmed, windows.CloseHandle(tree.job))
		}
	}
	return windows.CloseHandle(tree.job)
}

// processPID returns the Windows command process identifier.
func (*processTree) processPID(command *exec.Cmd) int {
	return command.Process.Pid
}
