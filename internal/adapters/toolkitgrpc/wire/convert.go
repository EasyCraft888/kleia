package wire

import (
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/pkg/toolkitpb"
)

// MaxMessageSize bounds a message the gateway sends: its server's send
// limit and the desktop client's receive limit (ADR 0084 § Transport).
const MaxMessageSize = 64 << 20

// capabilities maps the port's capabilities to the proto's.
var capabilities = map[ports.Capability]toolkitpb.Capability{
	ports.CapabilityEmbedding:        toolkitpb.Capability_CAPABILITY_EMBEDDING,
	ports.CapabilityDocumentAnalysis: toolkitpb.Capability_CAPABILITY_DOCUMENT_ANALYSIS,
	ports.CapabilityTranscription:    toolkitpb.Capability_CAPABILITY_TRANSCRIPTION,
	ports.CapabilityVectorStore:      toolkitpb.Capability_CAPABILITY_VECTOR_STORE,
	ports.CapabilityLightModel:       toolkitpb.Capability_CAPABILITY_LIGHT_MODEL,
}

// CapabilitiesToProto converts capabilities; an unknown one is dropped.
func CapabilitiesToProto(values []ports.Capability) []toolkitpb.Capability {
	out := make([]toolkitpb.Capability, 0, len(values))
	for _, capability := range values {
		if wireCapability, ok := capabilities[capability]; ok {
			out = append(out, wireCapability)
		}
	}
	return out
}

// CapabilitiesFromProto converts capabilities; an unknown one (a newer
// gateway's) is dropped.
func CapabilitiesFromProto(values []toolkitpb.Capability) []ports.Capability {
	out := make([]ports.Capability, 0, len(values))
	for _, wireCapability := range values {
		for capability, candidate := range capabilities {
			if wireCapability == candidate {
				out = append(out, capability)
			}
		}
	}
	return out
}

// PurposeToProto converts an embedding purpose.
func PurposeToProto(purpose ports.EmbedPurpose) toolkitpb.EmbedPurpose {
	if purpose == ports.EmbedQuery {
		return toolkitpb.EmbedPurpose_EMBED_PURPOSE_QUERY
	}
	return toolkitpb.EmbedPurpose_EMBED_PURPOSE_DOCUMENT
}

// PurposeFromProto converts an embedding purpose; unspecified is a document,
// the purpose that adds no query prompt.
func PurposeFromProto(purpose toolkitpb.EmbedPurpose) ports.EmbedPurpose {
	if purpose == toolkitpb.EmbedPurpose_EMBED_PURPOSE_QUERY {
		return ports.EmbedQuery
	}
	return ports.EmbedDocument
}

// VectorsToProto converts vectors.
func VectorsToProto(vectors [][]float32) []*toolkitpb.Vector {
	out := make([]*toolkitpb.Vector, len(vectors))
	for i, vector := range vectors {
		out[i] = &toolkitpb.Vector{Values: vector}
	}
	return out
}

// VectorsFromProto converts vectors.
func VectorsFromProto(vectors []*toolkitpb.Vector) [][]float32 {
	out := make([][]float32, len(vectors))
	for i, vector := range vectors {
		out[i] = vector.GetValues()
	}
	return out
}

// ExtractedTextToProto converts a document's text.
func ExtractedTextToProto(text ports.ExtractedText) *toolkitpb.ExtractedText {
	out := &toolkitpb.ExtractedText{Pages: text.Pages, Text: text.Text}
	for _, chapter := range text.Chapters {
		out.Chapters = append(out.Chapters, &toolkitpb.Chapter{Title: chapter.Title, Text: chapter.Text})
	}
	return out
}

// ExtractedTextFromProto converts a document's text.
func ExtractedTextFromProto(message *toolkitpb.ExtractedText) ports.ExtractedText {
	out := ports.ExtractedText{Pages: message.GetPages(), Text: message.GetText()}
	for _, chapter := range message.GetChapters() {
		out.Chapters = append(out.Chapters, ports.ExtractedChapter{Title: chapter.GetTitle(), Text: chapter.GetText()})
	}
	return out
}

// TranscriptToProto converts a transcript; its provider stays on the
// desktop.
func TranscriptToProto(transcript ports.Transcript) *toolkitpb.Transcript {
	out := &toolkitpb.Transcript{Language: transcript.Language, Duration: durationpb.New(transcript.Duration), Decoder: transcript.Decoder}
	for _, segment := range transcript.Segments {
		out.Segments = append(out.Segments, &toolkitpb.Transcript_Segment{
			Start: durationpb.New(segment.Start), End: durationpb.New(segment.End), Text: segment.Text,
		})
	}
	return out
}

// TranscriptFromProto converts a transcript, with no provider.
func TranscriptFromProto(message *toolkitpb.Transcript) ports.Transcript {
	out := ports.Transcript{Language: message.GetLanguage(), Duration: message.GetDuration().AsDuration(), Decoder: message.GetDecoder()}
	for _, segment := range message.GetSegments() {
		out.Segments = append(out.Segments, ports.TranscriptSegment{
			Start: segment.GetStart().AsDuration(), End: segment.GetEnd().AsDuration(), Text: segment.GetText(),
		})
	}
	return out
}

// UploadPurposeFromProto converts an upload's purpose; unspecified, or a
// newer client's, is "", which the core refuses.
func UploadPurposeFromProto(purpose toolkitpb.UploadPurpose) gateway.UploadPurpose {
	switch purpose { //nolint:exhaustive // the others are refused
	case toolkitpb.UploadPurpose_UPLOAD_PURPOSE_DOCUMENT:
		return gateway.PurposeDocument
	case toolkitpb.UploadPurpose_UPLOAD_PURPOSE_AUDIO:
		return gateway.PurposeAudio
	}
	return ""
}

// jobStates maps the core's job states to the proto's.
var jobStates = map[gateway.JobState]toolkitpb.JobState{
	gateway.JobQueued:    toolkitpb.JobState_JOB_STATE_QUEUED,
	gateway.JobRunning:   toolkitpb.JobState_JOB_STATE_RUNNING,
	gateway.JobSucceeded: toolkitpb.JobState_JOB_STATE_SUCCEEDED,
	gateway.JobFailed:    toolkitpb.JobState_JOB_STATE_FAILED,
	gateway.JobCanceled:  toolkitpb.JobState_JOB_STATE_CANCELED,
	gateway.JobLost:      toolkitpb.JobState_JOB_STATE_LOST,
}

// UpdateToProto converts one update of Jobs.Watch: its progress, its
// result, or its failure as a google.rpc.Status (ToStatus).
func UpdateToProto(update gateway.Update) *toolkitpb.WatchResponse {
	out := &toolkitpb.WatchResponse{Cursor: update.Cursor}
	switch {
	case update.Error != nil:
		out.Event = &toolkitpb.WatchResponse_Error{Error: ToStatus(update.Error).Proto()}
	case update.Result != nil:
		out.Event = &toolkitpb.WatchResponse_Document{Document: ExtractedTextToProto(*update.Result)}
	case update.Transcript != nil:
		out.Event = &toolkitpb.WatchResponse_Transcript{Transcript: TranscriptToProto(*update.Transcript)}
	default:
		out.Event = &toolkitpb.WatchResponse_Progress{Progress: &toolkitpb.Progress{
			State: jobStates[update.State], QueuePosition: uint32(max(update.QueuePosition, 0)), //nolint:gosec // a queue's place
			Elapsed: durationpb.New(update.Elapsed),
		}}
	}
	return out
}
