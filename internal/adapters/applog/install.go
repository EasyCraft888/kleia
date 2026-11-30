package applog

import (
	"io"
	"log/slog"

	"github.com/easycraft/kleia/internal/ports"
)

// Install makes the logs switch the process-wide default: every slog record,
// and every line of the log package (slog.SetDefault redirects it), is
// written to w as text unless incognito silences it.
//
// The sink is a concrete handler on w, never slog.Default().Handler(): the
// built-in default handler writes through the log package, which
// slog.SetDefault redirects back into the new default, so the first record
// would deadlock on the log.Logger mutex.
func Install(writer io.Writer, mode ports.Incognito) {
	slog.SetDefault(slog.New(NewHandler(slog.NewTextHandler(writer, nil), mode)))
}
