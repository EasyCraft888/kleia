package fsguard

import (
	"fmt"
	"os"

	"github.com/easycraft/kleia/internal/errcode"
)

// CheckSandboxFiles is the check made on the two files of a sandboxed model,
// by Start, the settings and the picker alike: the program and the model
// file are regular files, and the model file lies in no protected zone. A
// refusal is an error code.
func CheckSandboxFiles(executable, modelPath string, protected []string) error {
	if info, err := os.Stat(executable); err != nil || !info.Mode().IsRegular() {
		return errcode.New(errcode.SandboxExecutableMissing) //nolint:wrapcheck // the code is the error
	}
	if info, err := os.Stat(modelPath); err != nil || !info.Mode().IsRegular() {
		return errcode.New(errcode.SandboxModelMissing) //nolint:wrapcheck // the code is the error
	}
	if _, err := CheckProtected(modelPath, protected); err != nil {
		return errcode.Wrap(errcode.SandboxModelProtected, fmt.Errorf("sandbox: %w", err))
	}
	return nil
}
