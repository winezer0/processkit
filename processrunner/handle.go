package processrunner

import (
	"context"
	"errors"
	"log/slog"
	"os/exec"
	"sync"
	"time"
)

// Handle owns one running process; its methods may be called concurrently.
// Handles must be obtained from Start rather than constructed directly.
type Handle struct {
	state          *execution
	cancel         context.CancelCauseFunc
	done           chan struct{}
	err            error
	cleanupErr     error
	fileStates     []fileSnapshot
	tree           *processTree
	resourceMu     sync.Mutex
	resources      ResourceUsage
	resourcesErr   error
	resourcesFinal bool
}

// ResourceUsage reads live accounting or the final accounting retained before Job closure.
func (handle *Handle) ResourceUsage() (ResourceUsage, error) {
	handle.resourceMu.Lock()
	defer handle.resourceMu.Unlock()
	if handle.resourcesFinal {
		return handle.resources, handle.resourcesErr
	}
	return handle.tree.resourceUsage(nil)
}

// Snapshot returns an independent copy of the current process metadata.
func (handle *Handle) Snapshot() Snapshot { return handle.state.snapshotCopy() }

// Stop requests cancellation of the process tree and is safe to call repeatedly.
// Call Wait and inspect CleanupError to confirm process-resource cleanup.
func (handle *Handle) Stop() { handle.cancel(context.Canceled) }

// Done closes after bounded cleanup, output draining and log closure attempts.
// Inspect CleanupError: a failed attempt does not confirm process exit.
func (handle *Handle) Done() <-chan struct{} { return handle.done }

// CleanupError reports cleanup failures after Done closes, excluding requested cancellation.
func (handle *Handle) CleanupError() error {
	<-handle.done
	return handle.cleanupErr
}

// Wait returns an independent final result and may be called by multiple waiters.
// Canceling the wait context does not stop the process; use Stop for that.
func (handle *Handle) Wait(ctx context.Context) (Result, error) {
	select {
	case <-handle.done:
		return handle.state.result(), handle.err
	default:
	}
	select {
	case <-handle.done:
		return handle.state.result(), handle.err
	case <-ctx.Done():
		return Result{}, ctx.Err()
	}
}

// waitProcess finalizes a command before publishing its result to every waiter.
func (handle *Handle) waitProcess(ctx context.Context, command *exec.Cmd, tree *processTree, logs *outputLogs, invocation invocationConfig, options RunOptions) {
	defer close(handle.done)
	defer handle.cancel(context.Canceled)
	done := make(chan error, 1)
	waitingCommand := *command
	waitFinished := make(chan struct{})
	go func() { err := waitCommand(&waitingCommand); close(waitFinished); done <- err }()
	var err error
	reason := StopExited
	var ticker *time.Ticker
	var activity <-chan time.Time
	if len(options.ResultFiles) > 0 || options.StopOnIdle {
		pollInterval := fileActivityPollInterval
		if options.StopOnIdle && options.IdleTimeout/4 < pollInterval {
			pollInterval = max(options.IdleTimeout/4, time.Millisecond)
		}
		ticker = time.NewTicker(pollInterval)
		activity = ticker.C
		defer ticker.Stop()
	}
	fileStates := handle.fileStates

	for {
		select {
		case err = <-done:
			goto processStopped
		case err = <-logs.pipes.failures():
			stopErr := tree.terminate(command)
			handle.cleanupErr = errors.Join(handle.cleanupErr, stopErr)
			select {
			case waitErr := <-done:
				err = errors.Join(err, waitErr, stopErr)
			case <-time.After(processStopTimeout):
				forceErr := tree.forceTerminate(command)
				handle.cleanupErr = errors.Join(handle.cleanupErr, forceErr)
				waitErr := waitProcessExit(done, processForceTimeout)
				handle.cleanupErr = errors.Join(handle.cleanupErr, waitErr)
				err = errors.Join(err, stopErr, forceErr, waitErr)
			}
			goto processStopped
		case <-ctx.Done():
			cause := context.Cause(ctx)
			reason = stopReasonFor(cause)
			stopErr := tree.terminate(command)
			handle.cleanupErr = errors.Join(handle.cleanupErr, stopErr)
			select {
			case <-done:
			case <-time.After(processStopTimeout):
				stopErr = errors.Join(stopErr, tree.forceTerminate(command))
				handle.cleanupErr = errors.Join(handle.cleanupErr, stopErr)
				handle.cleanupErr = errors.Join(handle.cleanupErr, waitProcessExit(done, processForceTimeout))
			}
			if reason == StopIdle || reason == StopDeadline {
				err = stopErr
			} else {
				err = errors.Join(cause, stopErr)
			}
			goto processStopped
		case <-activity:
			currentFiles := snapshotFiles(options.ResultFiles)
			if !sameFileSnapshots(fileStates, currentFiles) {
				fileStates = currentFiles
				if activityErr := handle.state.recordActivity(time.Now().UTC(), false, ActivityResultFiles, true); activityErr != nil {
					stopErr := tree.terminate(command)
					handle.cleanupErr = errors.Join(handle.cleanupErr, stopErr)
					select {
					case waitErr := <-done:
						err = errors.Join(activityErr, waitErr, stopErr)
					case <-time.After(processStopTimeout):
						forceErr := tree.forceTerminate(command)
						handle.cleanupErr = errors.Join(handle.cleanupErr, forceErr)
						waitErr := waitProcessExit(done, processForceTimeout)
						handle.cleanupErr = errors.Join(handle.cleanupErr, waitErr)
						err = errors.Join(activityErr, stopErr, forceErr, waitErr)
					}
					goto processStopped
				}
			}
			if options.StopOnIdle && handle.state.idleFor(options, time.Now().UTC()) {
				handle.cancel(errStopOnIdle)
			}
		}
	}

processStopped:
	select {
	case <-waitFinished:
		command.ProcessState = waitingCommand.ProcessState
	default:
	}
	// Linux guardian already cleaned the group before reaping its reserved PID.
	handle.cleanupErr = errors.Join(handle.cleanupErr, tree.cleanup(command))
	handle.resourceMu.Lock()
	handle.resources, handle.resourcesErr = tree.resourceUsage(command.ProcessState)
	handle.resourcesFinal = true
	handle.cleanupErr = errors.Join(handle.cleanupErr, handle.resourcesErr, tree.close())
	handle.resourceMu.Unlock()
	err = errors.Join(err, handle.cleanupErr)
	drainErr := errors.Join(logs.pipes.wait(outputDrainTimeout), logs.flush(), invocation.stdio.close())
	handle.cleanupErr = errors.Join(handle.cleanupErr, drainErr)
	err = errors.Join(err, drainErr)
	// Preserve external cancellation if it arrived while cleanup was finishing.
	if reason == StopExited && ctx.Err() != nil {
		cause := context.Cause(ctx)
		reason = stopReasonFor(cause)
		if reason != StopIdle && reason != StopDeadline {
			err = errors.Join(err, cause)
		}
	}
	result := handle.state.result()
	if invocation.RequireCompleteOutput && len(result.Output) < int(result.OutputBytes) {
		err = errors.Join(err, ErrOutputLimit)
	}
	status := executionStatus(err)
	if reason == StopDeadline {
		status = StateTimedOut
	} else if reason == StopCanceled {
		status = StateCanceled
	}
	handle.state.finish(status, commandExitCode(command))
	handle.state.setStopReason(reason)
	closeErr := logs.close()
	handle.cleanupErr = errors.Join(handle.cleanupErr, closeErr)
	handle.err = errors.Join(err, closeErr)
	slog.Debug(managedCleanupMessage, "name", invocation.Name, "workspace", invocation.Directory, "pid", handle.state.snapshotCopy().PID, "reason", reason, "elapsed", time.Since(handle.state.snapshotCopy().StartedAt), "cleanup_error", handle.cleanupErr)
	finalStatus := executionStatus(handle.err)
	if reason == StopDeadline {
		finalStatus = StateTimedOut
	} else if reason == StopCanceled {
		finalStatus = StateCanceled
	}
	if finalStatus != status {
		handle.state.finish(finalStatus, commandExitCode(command))
		handle.state.setStopReason(reason)
	}
}

// ErrExitUnconfirmed means cleanup ended without observing the root process exit.
var ErrExitUnconfirmed = errors.New(exitUnconfirmedMessage)

const exitUnconfirmedMessage = "managed process exit was not confirmed"

// waitProcessExit bounds final exit confirmation after forced termination.
func waitProcessExit(done <-chan error, timeout time.Duration) error {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case err := <-done:
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return nil
		}
		return err
	case <-timer.C:
		return ErrExitUnconfirmed
	}
}

// waitCommandBounded retains a reaper while bounding a failed startup rollback.
func waitCommandBounded(command *exec.Cmd) error {
	copy := *command
	done := make(chan error, 1)
	go func() { done <- waitCommand(&copy) }()
	return waitProcessExit(done, processForceTimeout)
}

// executionStatus gives cancellation precedence over output and cleanup failures.
func executionStatus(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return StateTimedOut
	}
	if errors.Is(err, context.Canceled) {
		return StateCanceled
	}
	if err != nil {
		return StateFailed
	}
	return StateSuccess
}

// commandExitCode preserves an unknown exit status if the kernel wait failed.
func commandExitCode(command *exec.Cmd) int {
	if command.ProcessState == nil {
		return -1
	}
	return command.ProcessState.ExitCode()
}
