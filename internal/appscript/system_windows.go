package appscript

import (
	"errors"
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// The only OS-specific file of the package, with its stub
// (system_other.go): what Windows is asked.

// COMRegistered tells whether a COM class is registered: its ProgID has a
// CLSID under HKEY_CLASSES_ROOT. It reads the registry only, and never
// creates the object.
func COMRegistered(progID string) bool {
	k, err := registry.OpenKey(registry.CLASSES_ROOT, progID+`\CLSID`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	_ = k.Close()
	return true
}

// systemRoot is the Windows directory, as the system gives it.
func systemRoot() (string, error) {
	dir, err := windows.GetSystemWindowsDirectory()
	if err != nil {
		return "", errors.Join(errors.New("appscript: no Windows directory"), err)
	}
	return dir, nil
}

// hideWindow runs cmd without a console window.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
}
