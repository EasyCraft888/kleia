//go:build !windows && !darwin

package procsup

import "os/exec"

// track has nothing to follow here: on Linux the sandbox runs the program
// in its own pid namespace, killed with its first process.
func track(*exec.Cmd) (func(), error) { return func() {}, nil }
