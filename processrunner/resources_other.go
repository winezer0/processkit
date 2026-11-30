//go:build !windows

package processrunner

import "os"

// configure rejects limits that cannot be enforced on this platform.
func (*processTree) configure(options StartOptions) error {
	if options.Limits.CPUPercent != 0 || options.Limits.MemoryCommitBytes != 0 {
		return ErrResourceLimitsUnsupported
	}
	return nil
}

// resourceUsage reports no Windows Job accounting on other platforms.
func (*processTree) resourceUsage(*os.ProcessState) (ResourceUsage, error) {
	return ResourceUsage{}, nil
}
