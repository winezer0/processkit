//go:build unix && !linux && !darwin

package processrunner

import (
	"errors"
	"syscall"
)

// stopProcessGroup preserves the platform's process-group signaling contract.
func stopProcessGroup(groupID int) (bool, error) {
	err := syscall.Kill(-groupID, syscall.SIGKILL)
	if errors.Is(err, syscall.ESRCH) {
		return true, nil
	}
	return false, err
}
