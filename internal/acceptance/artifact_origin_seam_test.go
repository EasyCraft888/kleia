package acceptance_test

import (
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/artifact"
	"github.com/easycraft/kleia/internal/modules/files"
	"github.com/easycraft/kleia/internal/ports"
)

// F7-6 seam: the only place the steps of origin.feature reach what F7-6
// creates — the one place that decides whether reading a file that has an
// artifact record contaminates the reader (ADR 0088, "Reading an artifact
// back"), given to the files tools and to the attachments the user picks or
// drops, wired as cmd/assistant does:
//
//	withArtifactOrigins: deps.Origins = artifact.NewOrigins(store)
//	  (files.Deps.Origins ports.ArtifactOrigins; ports.ArtifactOrigins is
//	  Contaminating(ctx, path string, content func() ([]byte, error))
//	  (bool, error), built in internal/domain/artifact over
//	  ports.ArtifactStore.ArtifactByPath and the SHA-256 of the content,
//	  read only for a file with a record; an error counts as contaminating).
//
//	withAttachmentOrigins: world.options = append(world.options,
//	  wails.WithArtifactOrigins(artifact.NewOrigins(store))) (the ChatService
//	  option the registrar of picked and dropped files asks with the source
//	  path; sending the message then marks the conversation contaminated).
//
// Nothing else in the steps names these declarations.

// withArtifactOrigins gives the files tools the origin of the artifacts.
func withArtifactOrigins(deps *files.Deps, store ports.ArtifactStore) {
	deps.Origins = artifact.NewOrigins(store)
}

// withAttachmentOrigins gives the registrar of the user's attachments the
// origin of the artifacts, before the send world builds its services.
func withAttachmentOrigins(world *sendWorld, store ports.ArtifactStore) {
	world.options = append(world.options, wails.WithArtifactOrigins(artifact.NewOrigins(store)))
}
