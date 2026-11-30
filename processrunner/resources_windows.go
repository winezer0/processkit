//go:build windows

package processrunner

import (
	"errors"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

const invalidResourceLimitsMessage = "invalid Windows job resource limits"

// configure applies resource policy before CreateProcess can execute child code.
func (tree *processTree) configure(options StartOptions) error {
	limits := options.Limits
	if limits.CPUPercent > 100 || limits.MemoryCommitBytes > uint64(^uintptr(0)) {
		return errors.New(invalidResourceLimitsMessage)
	}
	tree.hideWindow = options.HideWindow
	if limits.MemoryCommitBytes > 0 {
		info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
		info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | windows.JOB_OBJECT_LIMIT_JOB_MEMORY
		info.JobMemoryLimit = uintptr(limits.MemoryCommitBytes)
		if _, err := windows.SetInformationJobObject(tree.job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
			return err
		}
	}
	if limits.CPUPercent > 0 {
		cpu := struct{ Flags, Rate uint32 }{Flags: 0x1 | 0x4, Rate: limits.CPUPercent * 100}
		if _, err := windows.SetInformationJobObject(tree.job, 15, uintptr(unsafe.Pointer(&cpu)), uint32(unsafe.Sizeof(cpu))); err != nil {
			return err
		}
	}
	return nil
}

// resourceUsage reads peak commit memory while the Job is still owned.
func (tree *processTree) resourceUsage(state *os.ProcessState) (ResourceUsage, error) {
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	err := windows.QueryInformationJobObject(tree.job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil)
	usage := ResourceUsage{PeakJobCommitBytes: uint64(info.PeakJobMemoryUsed)}
	if state != nil {
		usage.UserTime = state.UserTime()
		usage.SystemTime = state.SystemTime()
	}
	return usage, err
}
