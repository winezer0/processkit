package processrunner

import (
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

// ResourceUsage reports Windows kernel accounting; other platforms return zero values.
type ResourceUsage struct {
	PeakJobCommitBytes uint64
	// UserTime and SystemTime describe the Windows root process after Done closes.
	UserTime   time.Duration
	SystemTime time.Duration
}

// invocationConfig keeps Handle-owned transport state private.
type invocationConfig struct {
	Invocation
	stdin  *os.File
	stdout *os.File
	stdio  *Stdio
}
