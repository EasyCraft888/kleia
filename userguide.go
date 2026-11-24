package kleia

import "embed"

// UserGuide holds the user guide: the English pages of docs/user, their
// French translations in docs/user/fr and the order of the pages in
// docs/user/toc.json. The help module serves it to the assistant (ADR 0006);
// the frontend embeds its own copy through frontend/dist.
//
//go:embed docs/user/toc.json docs/user/*.md docs/user/fr/*.md
var UserGuide embed.FS
