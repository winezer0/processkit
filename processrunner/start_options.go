package processrunner

import (
	"context"
	"errors"
	"os"
	"time"
)

// ErrResourceLimitsUnsupported rejects hard limits on platforms without enforcement.
var ErrResourceLimitsUnsupported = errors.New(resourceLimitsUnsupportedMessage)

const resourceLimitsUnsupportedMessage = "hard process resource limits are unsupported on this platform"

// ResourceLimits applies to the entire owned Windows job, including descendants.
type ResourceLimits struct {
	CPUPercent        uint32
	MemoryCommitBytes uint64
}

// StartOptions extends execution without changing the original public value types.
type StartOptions struct {
	RunOptions RunOptions
	Limits     ResourceLimits
	HideWindow bool
}

// ResourceUsage reports Windows kernel accounting; other platforms return zero values.
type ResourceUsage struct {
	PeakJobCommitBytes uint64
	// UserTime and SystemTime describe the Windows root process after Done closes.
	UserTime   time.Duration
	SystemTime time.Duration
}

// invocationConfig keeps transport state out of the source-compatible Invocation.
type invocationConfig struct {
	Invocation
	stdin    *os.File
	stdout   *os.File
	stdio    *Stdio
	settings StartOptions
}

// StartWithOptions starts an owned process with optional platform resource limits.
func StartWithOptions(ctx context.Context, invocation Invocation, options StartOptions) (*Handle, error) {
	return start(ctx, invocationConfig{Invocation: invocation, settings: options}, options.RunOptions, true)
}
