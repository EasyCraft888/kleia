//go:build !windows

package acceptance_test

import "syscall"

// processAlive tells whether a process runs (signal 0 checks without
// sending anything).
func processAlive(pid int) bool { return syscall.Kill(pid, 0) == nil }
