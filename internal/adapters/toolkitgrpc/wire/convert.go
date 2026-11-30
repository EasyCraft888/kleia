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
}

// CapabilitiesToProto converts capabilities; an unknown one is dropped.
func CapabilitiesToProto(cs []ports.Capability) []toolkitpb.Capability {
	out := make([]toolkitpb.Capability, 0, len(cs))
	for _, c := range cs {
		if p, ok := capabilities[c]; ok {
			out = append(out, p)
		}
	}
	return out
}

// CapabilitiesFromProto converts capabilities; an unknown one (a newer
// gateway's) is dropped.
func CapabilitiesFromProto(ps []toolkitpb.Capability) []ports.Capability {
	out := make([]ports.Capability, 0, len(ps))
	for _, p := range ps {
		for c, q := range capabilities {
			if p == q {
				out = append(out, c)
			}
		}
	}
	return out
}

// PurposeToProto converts an embedding purpose.
func PurposeToProto(p ports.EmbedPurpose) toolkitpb.EmbedPurpose {
	if p == ports.EmbedQuery {
		return toolkitpb.EmbedPurpose_EMBED_PURPOSE_QUERY
	}
	return toolkitpb.EmbedPurpose_EMBED_PURPOSE_DOCUMENT
}

// PurposeFromProto converts an embedding purpose; unspecified is a document,
// the purpose that adds no query prompt.
func PurposeFromProto(p toolkitpb.EmbedPurpose) ports.EmbedPurpose {
	if p == toolkitpb.EmbedPurpose_EMBED_PURPOSE_QUERY {
		return ports.EmbedQuery
	}
	return ports.EmbedDocument
}

// VectorsToProto converts vectors.
func VectorsToProto(vs [][]float32) []*toolkitpb.Vector {
	out := make([]*toolkitpb.Vector, len(vs))
	for i, v := range vs {
		out[i] = &toolkitpb.Vector{Values: v}
	}
	return out
}

// VectorsFromProto converts vectors.
func VectorsFromProto(vs []*toolkitpb.Vector) [][]float32 {
	out := make([][]float32, len(vs))
	for i, v := range vs {
		out[i] = v.GetValues()
	}
	return out
}

// ExtractedTextToProto converts a document's text.
func ExtractedTextToProto(t ports.ExtractedText) *toolkitpb.ExtractedText {
	out := &toolkitpb.ExtractedText{Pages: t.Pages, Text: t.Text}
	for _, c := range t.Chapters {
		out.Chapters = append(out.Chapters, &toolkitpb.Chapter{Title: c.Title, Text: c.Text})
	}
	return out
}

// ExtractedTextFromProto converts a document's text.
func ExtractedTextFromProto(p *toolkitpb.ExtractedText) ports.ExtractedText {
	out := ports.ExtractedText{Pages: p.GetPages(), Text: p.GetText()}
	for _, c := range p.GetChapters() {
		out.Chapters = append(out.Chapters, ports.ExtractedChapter{Title: c.GetTitle(), Text: c.GetText()})
	}
	return out
}

// TranscriptToProto converts a transcript; its provider stays on the
// desktop.
func TranscriptToProto(t ports.Transcript) *toolkitpb.Transcript {
	out := &toolkitpb.Transcript{Language: t.Language, Duration: durationpb.New(t.Duration), Decoder: t.Decoder}
	for _, s := range t.Segments {
		out.Segments = append(out.Segments, &toolkitpb.Transcript_Segment{
			Start: durationpb.New(s.Start), End: durationpb.New(s.End), Text: s.Text,
		})
	}
	return out
}

// TranscriptFromProto converts a transcript, with no provider.
func TranscriptFromProto(p *toolkitpb.Transcript) ports.Transcript {
	out := ports.Transcript{Language: p.GetLanguage(), Duration: p.GetDuration().AsDuration(), Decoder: p.GetDecoder()}
	for _, s := range p.GetSegments() {
		out.Segments = append(out.Segments, ports.TranscriptSegment{
			Start: s.GetStart().AsDuration(), End: s.GetEnd().AsDuration(), Text: s.GetText(),
		})
	}
	return out
}

// UploadPurposeFromProto converts an upload's purpose; unspecified, or a
// newer client's, is "", which the core refuses.
func UploadPurposeFromProto(p toolkitpb.UploadPurpose) gateway.UploadPurpose {
	switch p { //nolint:exhaustive // the others are refused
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
func UpdateToProto(u gateway.Update) *toolkitpb.WatchResponse {
	out := &toolkitpb.WatchResponse{Cursor: u.Cursor}
	switch {
	case u.Error != nil:
		out.Event = &toolkitpb.WatchResponse_Error{Error: ToStatus(u.Error).Proto()}
	case u.Result != nil:
		out.Event = &toolkitpb.WatchResponse_Document{Document: ExtractedTextToProto(*u.Result)}
	case u.Transcript != nil:
		out.Event = &toolkitpb.WatchResponse_Transcript{Transcript: TranscriptToProto(*u.Transcript)}
	default:
		out.Event = &toolkitpb.WatchResponse_Progress{Progress: &toolkitpb.Progress{
			State: jobStates[u.State], QueuePosition: uint32(max(u.QueuePosition, 0)), //nolint:gosec // a queue's place
			Elapsed: durationpb.New(u.Elapsed),
		}}
	}
	return out
}
