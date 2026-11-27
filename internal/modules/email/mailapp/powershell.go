package mailapp

import (
	"context"

	"github.com/easycraft/kleia/internal/appscript"
)

// PowerShell is the Bridge of Windows: the PowerShell bridge of
// internal/appscript (the powershell.exe of the Windows directory, the
// JSON on its standard input, no console window) over the scripts of
// classic Outlook. Its zero value is ready to use.
type PowerShell struct {
	// path is the interpreter; the system's when empty (tests only).
	path string
}

var _ Bridge = PowerShell{}

// Run implements Bridge.
func (p PowerShell) Run(ctx context.Context, s Script, in any, out any) error {
	b := appscript.Bridge{Scripts: mailScripts, Interpreter: appscript.PowerShell, MaxOutput: maxOutput, Path: p.path}
	return fromAppScript(b.Run(ctx, string(s), in, out))
}
