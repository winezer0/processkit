//go:build darwin

package processrunner

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

type processTree struct {
	controlRead, controlWrite, statusRead, statusWrite *os.File
	processGroupID                                     int
}

func newProcessTree(command *exec.Cmd, invocation Invocation) (*processTree, error) {
	controlRead, controlWrite, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("create Darwin guardian control pipe: %w", err)
	}
	statusRead, statusWrite, err := os.Pipe()
	if err != nil {
		_ = controlRead.Close()
		_ = controlWrite.Close()
		return nil, fmt.Errorf("create Darwin guardian status pipe: %w", err)
	}
	tree := &processTree{controlRead: controlRead, controlWrite: controlWrite, statusRead: statusRead, statusWrite: statusWrite}
	payload, err := json.Marshal(invocation)
	if err != nil {
		_ = tree.close()
		return nil, fmt.Errorf("encode Darwin guardian invocation: %w", err)
	}
	executable, err := os.Executable()
	if err != nil {
		_ = tree.close()
		return nil, fmt.Errorf("locate Darwin guardian executable: %w", err)
	}
	command.Env = append(command.Environ(), darwinGuardianPayload+"="+base64.StdEncoding.EncodeToString(payload))
	command.Path, command.Args, command.Dir = executable, []string{executable, darwinGuardianArgument}, ""
	command.ExtraFiles = []*os.File{controlRead, statusWrite}
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return tree, nil
}

func (tree *processTree) attach(*exec.Cmd) error {
	_ = tree.controlRead.Close()
	tree.controlRead = nil
	_ = tree.statusWrite.Close()
	tree.statusWrite = nil
	var status darwinGuardianStatus
	err := json.NewDecoder(tree.statusRead).Decode(&status)
	_ = tree.statusRead.Close()
	tree.statusRead = nil
	if err != nil {
		return fmt.Errorf("read Darwin guardian startup status: %w", err)
	}
	if status.Error != "" {
		return errors.New(status.Error)
	}
	if status.ProcessGroupID <= 0 {
		return errors.New("Darwin guardian did not report a process group")
	}
	tree.processGroupID = status.ProcessGroupID
	return nil
}

func (tree *processTree) terminate(*exec.Cmd) error {
	if tree.controlWrite == nil {
		return nil
	}
	err := tree.controlWrite.Close()
	tree.controlWrite = nil
	return err
}
func (tree *processTree) forceTerminate(command *exec.Cmd) error {
	controlErr := tree.terminate(command)
	groupErr := error(nil)
	if tree.processGroupID > 0 {
		_, groupErr = stopProcessGroup(tree.processGroupID)
	}
	procErr := command.Process.Kill()
	if errors.Is(procErr, syscall.ESRCH) || errors.Is(procErr, os.ErrProcessDone) {
		procErr = nil
	}
	return errors.Join(controlErr, groupErr, procErr)
}
func (tree *processTree) close() error {
	var err error
	for _, f := range []*os.File{tree.controlRead, tree.controlWrite, tree.statusRead, tree.statusWrite} {
		if f != nil {
			err = errors.Join(err, f.Close())
		}
	}
	return err
}
func (*processTree) cleanup(*exec.Cmd) error { return nil }
func (tree *processTree) processPID(command *exec.Cmd) int {
	if tree.processGroupID > 0 {
		return tree.processGroupID
	}
	return command.Process.Pid
}
