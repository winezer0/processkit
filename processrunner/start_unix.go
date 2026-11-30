//go:build unix

package processrunner

import "os/exec"

// start uses the platform's configured process group or guardian.
func (tree *processTree) start(command *exec.Cmd) error { return command.Start() }

// waitCommand reaps the direct process exactly once.
func waitCommand(command *exec.Cmd) error { return command.Wait() }
