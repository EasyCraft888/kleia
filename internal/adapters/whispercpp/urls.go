package whispercpp

import "strings"

// Where the pinned downloads live. tools/pinwhisper builds the pins of
// release.go from these addresses, so that what is pinned is what is fetched.
const (
	releaseBase = "https://github.com/EasyCraft888/kleia/releases/download/"
	modelBase   = "https://huggingface.co/ggerganov/whisper.cpp/resolve/"
)

// ReleaseURL is the asset of a program ("whisper-cli", "ffmpeg-audio") for a
// target (GOOS_GOARCH) in the release tag of Kleia's repository.
func ReleaseURL(tag, program, target string) string {
	ext := ".tar.gz"
	if strings.HasPrefix(target, "windows_") {
		ext = ".zip"
	}
	return releaseBase + tag + "/" + program + "-" + target + ext
}

// ModelURL is the file of a model size ("small") at a revision of the
// whisper.cpp repository on Hugging Face.
func ModelURL(revision, size string) string {
	return modelBase + revision + "/ggml-" + size + ".bin"
}

// ModelFile is the name of the file of a model size in the models folder.
func ModelFile(size string) string { return "ggml-" + size + ".bin" }
