//go:build darwin

package processrunner

import (
	"errors"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// TestDarwinGroupMembership keeps unknown and live states distinct from zombies.
func TestDarwinGroupMembership(t *testing.T) {
	for _, tc := range []struct {
		name  string
		group int32
		state int8
		want  bool
	}{
		{"zombie", 42, darwinZombieState, false},
		{"running", 42, 2, true},
		{"unknown", 42, 0, true},
		{"other group", 43, 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			member := unix.KinfoProc{}
			member.Eproc.Pgid, member.Proc.P_stat = tc.group, tc.state
			if got := darwinGroupHasLiveMembers(42, []unix.KinfoProc{member}); got != tc.want {
				t.Fatalf("live=%v, want %v", got, tc.want)
			}
		})
	}
}

// TestDarwinExitObservationErrors proves EPERM is suppressed only after a successful exit observation.
func TestDarwinExitObservationErrors(t *testing.T) {
	for _, tc := range []struct {
		name                         string
		state                        int8
		signalErr, queryErr, wantErr error
	}{
		{"zombie-only permission", darwinZombieState, syscall.EPERM, nil, nil},
		{"live permission denied", 2, syscall.EPERM, nil, syscall.EPERM},
		{"unknown permission denied", 0, syscall.EPERM, nil, syscall.EPERM},
		{"query failure", darwinZombieState, nil, syscall.EIO, syscall.EIO},
		{"permission and query failure", darwinZombieState, syscall.EPERM, syscall.EIO, syscall.EPERM},
		{"live after deadline", 2, nil, nil, ErrExitUnconfirmed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			query := func(groupID int) ([]unix.KinfoProc, error) {
				member := unix.KinfoProc{}
				member.Eproc.Pgid, member.Proc.P_stat = int32(groupID), tc.state
				return []unix.KinfoProc{member}, tc.queryErr
			}
			exited, err := waitDarwinGroupExit(42, tc.signalErr, time.Now(), query)
			if exited != (tc.wantErr == nil) || !errors.Is(err, tc.wantErr) {
				t.Fatalf("exit=%v error=%v, want %v", exited, err, tc.wantErr)
			}
			if tc.queryErr != nil && !errors.Is(err, tc.queryErr) {
				t.Fatalf("lost query error: %v", err)
			}
		})
	}
}

// TestDarwinZombieGroupCleanup reproduces XNU's EPERM without reaping the owned child.
func TestDarwinZombieGroupCleanup(t *testing.T) {
	invocation := helperInvocation("output")
	command := exec.Command(invocation.Binary, invocation.Args...)
	command.Env = append(command.Environ(), "PROCESSRUNNER_TEST_HELPER=output")
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	// Keep the exited child unreaped until the zombie-only group has been checked.
	defer command.Wait()
	defer command.Process.Kill()
	groupID := command.Process.Pid
	deadline := time.Now().Add(10 * time.Second)
	for {
		members, err := unix.SysctlKinfoProcSlice(darwinGroupQuery, groupID)
		if err != nil {
			t.Fatal(err)
		}
		if len(members) > 0 && !darwinGroupHasLiveMembers(groupID, members) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("owned child did not reach zombie state")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := syscall.Kill(-groupID, syscall.SIGKILL); !errors.Is(err, syscall.EPERM) {
		t.Fatalf("zombie-only signal=%v, want EPERM", err)
	}
	if exited, err := stopProcessGroup(groupID); err != nil || !exited {
		t.Fatalf("exit=%v error=%v", exited, err)
	}
}
