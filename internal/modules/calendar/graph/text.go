package graph

import "github.com/easycraft/kleia/internal/htmltext"

// htmlText turns an event's HTML body into plain text (ADR 0080).
func htmlText(src string) string { return htmltext.Text(src) }
