//go:build windows

package processrunner

import (
	"golang.org/x/sys/windows"
	"testing"
	"unsafe"
)

// TestResourceLimitsApplyCommitAndCPU verifies the native Job policy.
func TestResourceLimitsApplyCommitAndCPU(t *testing.T) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(job)
	options := StartOptions{Limits: ResourceLimits{CPUPercent: 25, MemoryCommitBytes: 3 << 30}}
	if err := (&processTree{job: job}).configure(options); err != nil {
		t.Fatal(err)
	}
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	if err := windows.QueryInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits)), nil); err != nil {
		t.Fatal(err)
	}
	wantFlags := uint32(windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | windows.JOB_OBJECT_LIMIT_JOB_MEMORY)
	if limits.BasicLimitInformation.LimitFlags&wantFlags != wantFlags || uint64(limits.JobMemoryLimit) != options.Limits.MemoryCommitBytes {
		t.Fatalf("job commit limits flags=%#x limit=%d", limits.BasicLimitInformation.LimitFlags, limits.JobMemoryLimit)
	}
	var cpu struct{ ControlFlags, CPURate uint32 }
	if err := windows.QueryInformationJobObject(job, 15,
		uintptr(unsafe.Pointer(&cpu)), uint32(unsafe.Sizeof(cpu)), nil); err != nil {
		t.Fatal(err)
	}
	wantCPUFlags := uint32(0x1 | 0x4)
	if cpu.ControlFlags != wantCPUFlags || cpu.CPURate != 2500 {
		t.Fatalf("job CPU cap = %+v, want flags %#x rate 2500", cpu, wantCPUFlags)
	}
}
