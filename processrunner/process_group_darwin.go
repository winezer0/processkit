//go:build darwin

package processrunner

import (
	"errors"
	"fmt"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const (
	darwinZombieState       = 5 // SZOMB in XNU bsd/sys/proc.h.
	darwinGroupQuery        = "kern.proc.pgrp"
	darwinGroupQueryMessage = "inspect managed process group %d: %w"
)

// stopProcessGroup confirms no live members remain, including after zombie-only EPERM.
func stopProcessGroup(groupID int) (bool, error) {
	signalErr := syscall.Kill(-groupID, syscall.SIGKILL)
	if errors.Is(signalErr, syscall.ESRCH) {
		return true, nil
	}
	if signalErr != nil && !errors.Is(signalErr, syscall.EPERM) {
		return false, signalErr
	}
	return waitDarwinGroupExit(groupID, signalErr, time.Now().Add(processForceTimeout), readDarwinProcessGroup)
}

// readDarwinProcessGroup queries the kernel for members of one owned group.
func readDarwinProcessGroup(groupID int) ([]unix.KinfoProc, error) {
	return unix.SysctlKinfoProcSlice(darwinGroupQuery, groupID)
}

// waitDarwinGroupExit keeps permission and observation failures distinct from confirmed exit.
func waitDarwinGroupExit(groupID int, signalErr error, deadline time.Time, query func(int) ([]unix.KinfoProc, error)) (bool, error) {
	for {
		members, err := query(groupID)
		if err != nil {
			return false, errors.Join(signalErr, fmt.Errorf(darwinGroupQueryMessage, groupID, err))
		}
		if !darwinGroupHasLiveMembers(groupID, members) {
			return true, nil
		}
		if signalErr != nil {
			return false, signalErr
		}
		if !time.Now().Before(deadline) {
			return false, ErrExitUnconfirmed
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// darwinGroupHasLiveMembers excludes only zombies from the requested group.
func darwinGroupHasLiveMembers(groupID int, members []unix.KinfoProc) bool {
	for _, member := range members {
		if member.Eproc.Pgid == int32(groupID) && member.Proc.P_stat != darwinZombieState {
			return true
		}
	}
	return false
}
