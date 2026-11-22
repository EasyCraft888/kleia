//go:build !windows

package mailapp

import (
	"errors"
	"os/exec"
)

// The stub of system_windows.go: off Windows, no COM class is registered,
// there is no Windows directory, and there is no window to hide.

func comRegistered(string) bool { return false }

func systemRoot() (string, error) { return "", errors.New("mailapp: not Windows") }

func hideWindow(*exec.Cmd) {}
