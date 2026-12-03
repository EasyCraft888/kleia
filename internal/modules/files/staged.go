package files

import (
	"context"
	"errors"
	"fmt"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// StagedFile is the file a code run staged under handle in the running
// call's conversation (ADR 0087): files.create, artifact.create and
// artifact.update write it as their content. An unknown handle, one of
// another conversation, or no store at all, is code.staged_not_found.
func StagedFile(ctx context.Context, staged ports.StagedFiles, handle string) (ports.CodeFile, error) {
	notFound := func(cause error) error {
		return fmt.Errorf("no file of a code run of this conversation is held under %q; run the code again and use the handle it returns; nothing was written: %w",
			handle, errcode.Wrap(errcode.CodeStagedNotFound, cause, "handle", handle))
	}
	if staged == nil {
		return ports.CodeFile{}, notFound(ports.ErrStagedNotFound)
	}
	invocation, _ := command.InvocationFrom(ctx)
	file, err := staged.Get(invocation.Conversation, handle)
	if errors.Is(err, ports.ErrStagedNotFound) {
		return ports.CodeFile{}, notFound(err)
	}
	if err != nil {
		return ports.CodeFile{}, fmt.Errorf("staged file %s: %w", handle, err)
	}
	return file, nil
}
