// Package whispercpp transcribes audio and video on the user's machine
// (ADR 0036). A downloaded ffmpeg decodes the file to 16 kHz mono WAV, then
// one whisper-cli process runs on it and exits; the transcript carries
// timestamped segments and the detected language.
//
// Neither program is embedded. Each is pinned per target (URL, SHA-256,
// size), downloaded on first use, extracted into Kleia's data folder and
// checked against its manifest before every start. The speech model is never
// downloaded by Transcribe: a missing model is a *ports.ModelMissingError,
// and only Download fetches it. Every process runs under procsup, so none
// outlives Kleia.
package whispercpp
