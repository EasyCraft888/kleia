package redis_test

import (
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/redis"
	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/ports"
)

func TestATranscriptionJobAndAnAudioUploadAreReadBack(t *testing.T) {
	_, client := server(t)
	jobs, uploads := redis.NewJobs(client), redis.NewUploads(client)
	transcript := &ports.Transcript{Language: "fr", Duration: 6 * time.Second, Decoder: "x",
		Segments: []ports.TranscriptSegment{{Start: time.Second, End: 2 * time.Second, Text: "Bonjour"}}}
	job := gateway.Job{ID: "j", Owner: "default", Upstream: "speaches", UploadID: "u", Language: "fr",
		MaxDuration: time.Hour, State: gateway.JobSucceeded, Transcript: transcript}
	if err := jobs.Put(ctx, job, time.Minute); err != nil {
		t.Fatal(err)
	}
	got, err := jobs.Get(ctx, "default", "j")
	if err != nil || got.Language != "fr" || got.MaxDuration != time.Hour || got.Transcript == nil ||
		got.Transcript.Text() != "Bonjour" || got.Transcript.Segments[0].Start != time.Second || got.Transcript.Duration != 6*time.Second {
		t.Fatalf("got %+v, %v", got, err)
	}
	if err := uploads.Begin(ctx, gateway.Upload{ID: "a", Owner: "default", Purpose: gateway.PurposeAudio, Size: 3}, time.Minute); err != nil {
		t.Fatal(err)
	}
	if upload, err := uploads.Get(ctx, "a"); err != nil || upload.Purpose != gateway.PurposeAudio {
		t.Fatalf("upload %+v, %v", upload, err)
	}
}
