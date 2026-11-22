//go:build windows

package procsup

import (
	"fmt"
	"os/exec"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Command builds the command that runs the server. Windows has no
// supervisor: attach puts the server in a job object that the system kills
// with Kleia.
func Command(exe string, args, env []string, _ string) *exec.Cmd {
	cmd := exec.Command(exe, args...) //nolint:gosec,noctx // our verified runtime; its lifetime is the Server's
	cmd.Env = env
	cmd.SysProcAttr = &windows.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	return cmd
}

// Attach puts the server in a job object killed when its last handle
// closes: on Close, or when Kleia's process ends, crash included.
func Attach(cmd *exec.Cmd) (func(), error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, fmt.Errorf("procsup: job object: %w", err)
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil { //nolint:gosec // the documented call: a pointer to the struct and its size
		_ = windows.CloseHandle(job)
		return nil, fmt.Errorf("procsup: job object: %w", err)
	}
	proc, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid)) //nolint:gosec // a pid fits in 32 bits
	if err != nil {
		_ = windows.CloseHandle(job)
		return nil, fmt.Errorf("procsup: job object: %w", err)
	}
	defer func() { _ = windows.CloseHandle(proc) }()
	if err := windows.AssignProcessToJobObject(job, proc); err != nil {
		_ = windows.CloseHandle(job)
		return nil, fmt.Errorf("procsup: job object: %w", err)
	}
	return func() { _ = windows.CloseHandle(job) }, nil
}

// Terminate kills the server: Windows has no SIGTERM for a console-less
// process, and llama-server holds nothing to flush.
func Terminate(cmd *exec.Cmd) { _ = cmd.Process.Kill() }

// Kill kills the server.
func Kill(cmd *exec.Cmd) { _ = cmd.Process.Kill() }

// RunSupervisorIfAsked does nothing on Windows: the job object replaces the
// supervisor.
func RunSupervisorIfAsked() {}
