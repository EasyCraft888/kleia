package ports

import "context"

// Clipboard is the clipboard of the computer, write only (ADR 0071): Kleia
// puts a text on it and never reads it back. An error means the system
// refused the text; the clipboard module turns it into a coded error.
type Clipboard interface {
	WriteText(ctx context.Context, text string) error
}
