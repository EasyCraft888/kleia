package mailapp

import (
	"context"
	"errors"
	"fmt"

	"github.com/easycraft/kleia/internal/appscript"
)

// DefaultTimeout bounds one run when ctx has no deadline: Mail may have to
// start, or the user to answer the permission prompt.
const DefaultTimeout = appscript.DefaultTimeout

// maxOutput bounds what a script prints: a message with its source.
const maxOutput = 8 * maxSource

// OSAScript is the Bridge of macOS: the JXA bridge of internal/appscript
// (/usr/bin/osascript -l JavaScript <script file> <json>) over the Apple
// Mail scripts. Its zero value is ready to use.
type OSAScript struct {
	// path is the interpreter; osascript's when empty (tests only).
	path string
}

var _ Bridge = OSAScript{}

// Run implements Bridge.
func (o OSAScript) Run(ctx context.Context, s Script, in any, out any) error {
	b := appscript.Bridge{Scripts: mailScripts, Interpreter: appscript.JXA, MaxOutput: maxOutput, Path: o.path}
	return fromAppScript(b.Run(ctx, string(s), in, out))
}

// fromAppScript gives an error of internal/appscript this package's: a
// code its error, the app not answering ErrNoAnswer.
func fromAppScript(err error) error {
	if err == nil {
		return nil
	}
	var coded *appscript.Error
	if errors.As(err, &coded) {
		mapped, known := codes[coded.Code]
		switch {
		case known && coded.Err != nil:
			return fmt.Errorf("%w: %w", mapped, coded.Err)
		case known:
			return mapped
		}
		return fmt.Errorf("mailapp: the script failed (%s)", safeCode(coded.Code))
	}
	if errors.Is(err, appscript.ErrNoAnswer) {
		return fmt.Errorf("%w: %w", ErrNoAnswer, err)
	}
	return err
}
