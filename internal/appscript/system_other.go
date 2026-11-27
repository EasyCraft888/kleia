//go:build !windows

package appscript

import (
	"errors"
	"os/exec"
)

// The stub of system_windows.go: off Windows, no COM class is registered,
// there is no Windows directory, and there is no window to hide.

// COMRegistered is false: no COM class off Windows.
func COMRegistered(string) bool { return false }

func systemRoot() (string, error) { return "", errors.New("appscript: not Windows") }

func hideWindow(*exec.Cmd) {}
