//go:build windows

package processrunner

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	createAttributesMessage          = "create process attributes: %w"
	configureJobAttributeMessage     = "configure creation-time Windows job: %w"
	createOwnedProcessMessage        = "create job-owned process: %w"
	stdioFileRequiredMessage         = "managed Windows stdio must use file pipes"
	invalidWindowsEnvironmentMessage = "invalid Windows environment"
)

const jobListAttribute = 0x0002000d

// start assigns the owned job at CreateProcess time, before any child code runs.
// Windows 10 / Server 2016 or newer is required; attribute failure is fatal.
func (tree *processTree) start(command *exec.Cmd) (startErr error) {
	if command.Err != nil {
		return command.Err
	}
	attributes, err := windows.NewProcThreadAttributeList(2)
	if err != nil {
		return fmt.Errorf(createAttributesMessage, err)
	}
	defer attributes.Delete()
	jobs := []windows.Handle{tree.job}
	if err := attributes.Update(jobListAttribute, unsafe.Pointer(&jobs[0]), unsafe.Sizeof(jobs[0])); err != nil {
		return fmt.Errorf(configureJobAttributeMessage, err)
	}
	files, closeFiles, err := inheritedStandardFiles(command)
	if err != nil {
		return err
	}
	defer func() { startErr = errors.Join(startErr, closeFiles()) }()
	if err := attributes.Update(windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&files[0]), uintptr(len(files))*unsafe.Sizeof(files[0])); err != nil {
		return err
	}
	path := command.Path
	if !filepath.IsAbs(path) && command.Dir != "" {
		path = filepath.Join(command.Dir, path)
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return err
	}
	application, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	line, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(command.Args))
	if err != nil {
		return err
	}
	var directory *uint16
	if command.Dir != "" {
		directory, err = windows.UTF16PtrFromString(command.Dir)
		if err != nil {
			return err
		}
	}
	environment, err := windowsEnvironment(command.Env)
	if err != nil {
		return err
	}
	startup := windows.StartupInfoEx{ProcThreadAttributeList: attributes.List()}
	startup.Cb = uint32(unsafe.Sizeof(startup))
	startup.Flags = windows.STARTF_USESTDHANDLES
	startup.StdInput, startup.StdOutput, startup.StdErr = files[0], files[1], files[2]
	var process windows.ProcessInformation
	flags := uint32(windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT)
	if tree.hideWindow {
		flags |= windows.CREATE_NO_WINDOW
	}
	err = windows.CreateProcess(application, line, nil, nil, true,
		flags,
		&environment[0], directory, &startup.StartupInfo, &process)
	runtime.KeepAlive(jobs)
	if err != nil {
		return fmt.Errorf(createOwnedProcessMessage, err)
	}
	threadErr := windows.CloseHandle(process.Thread)
	owned, findErr := os.FindProcess(int(process.ProcessId))
	if findErr != nil || threadErr != nil {
		stopErr := windows.TerminateJobObject(tree.job, processExitCode)
		status, waitErr := windows.WaitForSingleObject(process.Process, 3000)
		if status == uint32(windows.WAIT_TIMEOUT) {
			waitErr = errors.Join(waitErr, ErrExitUnconfirmed)
		}
		closeErr := windows.CloseHandle(process.Process)
		if owned != nil {
			_ = owned.Release()
		}
		return errors.Join(findErr, threadErr, stopErr, waitErr, tree.waitEmpty(), closeErr)
	}
	if closeErr := windows.CloseHandle(process.Process); closeErr != nil {
		stopErr := windows.TerminateJobObject(tree.job, processExitCode)
		waitErr := waitCommandBounded(&exec.Cmd{Process: owned})
		return errors.Join(closeErr, stopErr, waitErr, tree.waitEmpty())
	}
	command.Process = owned
	return nil
}

// inheritedStandardFiles duplicates only stdio handles as inheritable handles.
func inheritedStandardFiles(command *exec.Cmd) ([]windows.Handle, func() error, error) {
	files := make([]windows.Handle, 0, 3)
	closeFiles := func() error {
		var err error
		for _, file := range files {
			err = errors.Join(err, windows.CloseHandle(file))
		}
		return err
	}
	input, ok := command.Stdin.(*os.File)
	if !ok || input == nil {
		var err error
		input, err = os.Open(os.DevNull)
		if err != nil {
			return nil, closeFiles, err
		}
		defer input.Close()
	}
	output, outOK := command.Stdout.(*os.File)
	stderr, errOK := command.Stderr.(*os.File)
	if !outOK || !errOK {
		return nil, closeFiles, errors.New(stdioFileRequiredMessage)
	}
	for _, file := range []*os.File{input, output, stderr} {
		var duplicate windows.Handle
		err := windows.DuplicateHandle(windows.CurrentProcess(), windows.Handle(file.Fd()), windows.CurrentProcess(), &duplicate, 0, true, windows.DUPLICATE_SAME_ACCESS)
		if err != nil {
			return nil, func() error { return nil }, errors.Join(err, closeFiles())
		}
		files = append(files, duplicate)
	}
	return files, closeFiles, nil
}

// windowsEnvironment builds the double-null terminated UTF-16 environment block.
func windowsEnvironment(entries []string) ([]uint16, error) {
	entries = append([]string(nil), entries...)
	sort.Slice(entries, func(i, j int) bool { return strings.ToUpper(entries[i]) < strings.ToUpper(entries[j]) })
	for _, entry := range entries {
		if strings.ContainsRune(entry, 0) {
			return nil, errors.New(invalidWindowsEnvironmentMessage)
		}
	}
	return utf16.Encode([]rune(strings.Join(entries, "\x00") + "\x00\x00")), nil
}

// waitCommand reaps the process created by the native job-aware launcher.
func waitCommand(command *exec.Cmd) error {
	state, err := command.Process.Wait()
	command.ProcessState = state
	if err == nil && !state.Success() {
		return &exec.ExitError{ProcessState: state}
	}
	return err
}
