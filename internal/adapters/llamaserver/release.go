package llamaserver

// Build is the pinned llama.cpp build embedded in Kleia (ADR 0014). A new
// build changes this constant and the archives below together.
const Build = "b12620"

// Archive is the official llama.cpp CPU build of one target.
type Archive struct {
	URL    string
	SHA256 string
}

// Releases are the pinned archives, by GOOS_GOARCH. tools/fetchllama
// downloads the one of the target, checks its SHA-256, keeps llama-server
// and its shared libraries, and writes the embedded payload.
var Releases = map[string]Archive{
	"darwin_arm64": {
		URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b12620/llama-b12620-bin-macos-arm64.tar.gz",
		SHA256: "7e0c724681cbec4a62b95c23bfde3a341fcb3c15fff1b2f52ab8026f56812c1d",
	},
	"darwin_amd64": {
		URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b12620/llama-b12620-bin-macos-x64.tar.gz",
		SHA256: "c9854c1504ec308d524d3a735145f3fffd4269d69b05bfb1e4607c6f932a4c9a",
	},
	"linux_amd64": {
		URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b12620/llama-b12620-bin-ubuntu-x64.tar.gz",
		SHA256: "74bb9abb909c85cc831a5ca7689e5478eaffd911705257f9e329ee2d37ae81e3",
	},
	"linux_arm64": {
		URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b12620/llama-b12620-bin-ubuntu-arm64.tar.gz",
		SHA256: "3027dfc592c6b4d88c237280b0551c3db8d45af947c836cbdc94a4ea3f275e8d",
	},
	"windows_amd64": {
		URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b12620/llama-b12620-bin-win-cpu-x64.zip",
		SHA256: "7a7b5359b7af7704c1b23d442eb537cdad0214c1ad55bc861038d6057c7dbf9b",
	},
	"windows_arm64": {
		URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b12620/llama-b12620-bin-win-cpu-arm64.zip",
		SHA256: "b237a81829acbf6fa0f7a1b74878a12d6c4b5fe98d41665c8271c2264649d722",
	},
}
