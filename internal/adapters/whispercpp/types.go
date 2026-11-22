package whispercpp

// Asset is a pinned download: an archive of a runtime.
type Asset struct {
	URL string
	// SHA256 is the hex checksum of the archive.
	SHA256 string
	// Size is the size of the archive, in bytes.
	Size int64
}

// Release is the runtime of one target: the program that transcribes and the
// one that decodes.
type Release struct {
	Whisper Asset
	FFmpeg  Asset
}

// pinned tells whether the asset is fully pinned: where to fetch it, what it
// must hash to and how big it is.
func (a Asset) pinned() bool {
	return a.URL != "" && len(a.SHA256) == 64 && a.Size > 0
}
