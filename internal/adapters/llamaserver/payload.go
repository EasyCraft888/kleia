package llamaserver

import (
	"io/fs"
	"runtime"
)

// Target is the GOOS_GOARCH of this build.
const Target = runtime.GOOS + "_" + runtime.GOARCH

// Payload is the runtime embedded in this build: ManifestName and
// ArchiveName, or nothing (ErrRuntimeMissing at Install).
func Payload() fs.FS {
	sub, err := fs.Sub(payloadFS, payloadDir)
	if err != nil {
		return payloadFS // payloadDir is a constant: never reached
	}
	return sub
}
