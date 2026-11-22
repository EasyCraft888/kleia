package attachment

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// DefaultMaxAudioDuration is the default duration limit of an audio or
// video attachment (E17-13).
const DefaultMaxAudioDuration = 60 * time.Minute

// NoSpeech is what the model reads of a transcript without any speech.
const NoSpeech = "[no speech detected]"

// IsTranscribed tells the kinds the model reads as their transcript, never
// as their sound (ADR 0038): audio, and the sound of a video.
func IsTranscribed(kind ports.AttachmentKind) bool {
	return kind == ports.AttachmentAudio || kind == ports.AttachmentVideo
}

// storedTranscript is the blob of a transcript (ADR 0038): its segments in
// milliseconds, the source the model's text and the "Show transcript"
// dialog are rendered from.
type storedTranscript struct {
	Language   string          `json:"language,omitempty"`
	DurationMS int64           `json:"durationMs"`
	Segments   []storedSegment `json:"segments"`
}

type storedSegment struct {
	StartMS int64  `json:"start"`
	EndMS   int64  `json:"end"`
	Text    string `json:"text"`
}

// EncodeTranscript is the blob of a transcript.
func EncodeTranscript(t ports.Transcript) ([]byte, error) {
	s := storedTranscript{Language: t.Language, DurationMS: t.Duration.Milliseconds(), Segments: make([]storedSegment, len(t.Segments))}
	for i, seg := range t.Segments {
		s.Segments[i] = storedSegment{StartMS: seg.Start.Milliseconds(), EndMS: seg.End.Milliseconds(), Text: seg.Text}
	}
	data, err := json.Marshal(s)
	if err != nil {
		return nil, fmt.Errorf("attachment: transcript: %w", err)
	}
	return data, nil
}

// DecodeTranscript reads the blob of a transcript; the decoder is not in it
// (the attachment keeps it).
func DecodeTranscript(data []byte) (ports.Transcript, error) {
	var s storedTranscript
	if err := json.Unmarshal(data, &s); err != nil {
		return ports.Transcript{}, fmt.Errorf("attachment: transcript: %w", err)
	}
	t := ports.Transcript{Language: s.Language, Duration: time.Duration(s.DurationMS) * time.Millisecond, Segments: make([]ports.TranscriptSegment, len(s.Segments))}
	for i, seg := range s.Segments {
		t.Segments[i] = ports.TranscriptSegment{
			Start: time.Duration(seg.StartMS) * time.Millisecond, End: time.Duration(seg.EndMS) * time.Millisecond, Text: seg.Text,
		}
	}
	return t, nil
}

// RenderTranscript is the text the model reads of a transcript: one
// "[hh:mm:ss] text" line per segment of speech, NoSpeech without any.
func RenderTranscript(t ports.Transcript) string {
	var b strings.Builder
	for _, seg := range t.Segments {
		text := strings.Join(strings.Fields(seg.Text), " ")
		if text == "" {
			continue
		}
		b.WriteString("[" + Clock(seg.Start) + "] " + text + "\n")
	}
	if b.Len() == 0 {
		return NoSpeech + "\n"
	}
	return b.String()
}

// Clock writes a time of a transcript, to the second below: "01:02:09".
func Clock(d time.Duration) string {
	s := int64(max(d, 0) / time.Second)
	return fmt.Sprintf("%02d:%02d:%02d", s/3600, s/60%60, s%60)
}

// TranscriptText is a whole transcript as the model reads it: between
// <file> delimiters naming the file and marking it as a transcript.
func TranscriptText(name, text string) string {
	return block(name, ` transcript="true"`, text)
}

// TruncatedTranscriptText is the head of a transcript over the text budget,
// followed by the truncation marker.
func TruncatedTranscriptText(name, head string, kept, total int) string {
	return truncated(name, ` transcript="true" truncated="true"`, head, kept, total)
}

// Getter reads the bytes of a blob.
type Getter func(ctx context.Context, id string) ([]byte, error)

// ReadPart is the text a model reads of a part read as text, before any
// budget: the rendered transcript of an audio or a video (its blob read with
// get; none yet is attachment.transcript_missing), the text of a document
// otherwise (its bytes read with get, then ReadDocument). A failure of get
// is returned as is.
func ReadPart(ctx context.Context, get Getter, x ports.TextExtractor, limits ports.AttachmentLimits, p ports.AttachmentPart) (Document, error) {
	if IsTranscribed(p.Kind) {
		if p.Transcript == nil || p.Transcript.ID == "" {
			return Document{}, refuse(errcode.AttachmentTranscriptMissing, "name", p.Name)
		}
		data, err := get(ctx, p.Transcript.ID)
		if err != nil {
			return Document{}, err
		}
		t, err := DecodeTranscript(data)
		if err != nil {
			return Document{}, err
		}
		return Document{Text: RenderTranscript(t)}, nil
	}
	data, err := get(ctx, p.ID)
	if err != nil {
		return Document{}, err
	}
	return ReadDocument(ctx, x, limits, p, data)
}

// TranscribeFunc transcribes the bytes of an audio or a video; it runs
// outside the Keeper's lock, and stops when ctx is cancelled. Its failure
// is returned as is.
type TranscribeFunc func(ctx context.Context, data []byte) (ports.Transcript, error)

// Transcribe makes, with fn, the transcript of a registered audio or video
// and stores it as a blob of its own, derived from the bytes and held with
// them (ADR 0038): the part then carries it, its duration and the length of
// the text the model reads. A transcript already held of these bytes is
// returned as is, and so is one a saved message keeps
// (ConversationStore.SavedTranscript): nothing is transcribed twice. The
// lock is not held while fn runs; an attachment the user removed meanwhile
// gets no transcript, and its blob is deleted unless referenced. Another
// kind is attachment.audio_unreadable; a failure of fn, or a cancellation,
// is returned as is.
func (k *Keeper) Transcribe(ctx context.Context, ref ports.AttachmentRef, fn TranscribeFunc) (ports.AttachmentPart, error) {
	k.mu.Lock()
	h, err := k.registered(ref)
	var part ports.AttachmentPart
	if err == nil {
		part = h.named(ref.Name)
	}
	k.mu.Unlock()
	switch {
	case err != nil:
		return ports.AttachmentPart{}, err
	case !IsTranscribed(part.Kind):
		return ports.AttachmentPart{}, refuse(errcode.AttachmentAudioUnreadable, "name", ref.Name)
	case part.Transcript != nil:
		return part, nil
	}
	if saved, t, ok, err := k.savedTranscript(ctx, part.ID); err != nil || ok {
		if err != nil {
			return ports.AttachmentPart{}, err
		}
		return k.keepTranscript(ctx, ref, saved, t, nil)
	}
	data, err := k.get(ctx, part.ID)
	if err != nil {
		return ports.AttachmentPart{}, err
	}
	t, err := fn(ctx, data)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ports.AttachmentPart{}, fmt.Errorf("attachment: %w", ctxErr)
	}
	if err != nil {
		return ports.AttachmentPart{}, err
	}
	blob, err := EncodeTranscript(t)
	if err != nil {
		return ports.AttachmentPart{}, err
	}
	return k.keepTranscript(ctx, ref, ports.AttachmentTranscript{Decoder: t.Decoder}, t, blob)
}

// savedTranscript returns the transcript a saved message keeps of these
// bytes, read from its blob while it is stored.
func (k *Keeper) savedTranscript(ctx context.Context, id string) (ports.AttachmentTranscript, ports.Transcript, bool, error) {
	if k.convs == nil {
		return ports.AttachmentTranscript{}, ports.Transcript{}, false, nil
	}
	saved, err := k.convs.SavedTranscript(ctx, id)
	if err != nil {
		return ports.AttachmentTranscript{}, ports.Transcript{}, false, fmt.Errorf("attachment: %w", err)
	}
	if saved == nil {
		return ports.AttachmentTranscript{}, ports.Transcript{}, false, nil
	}
	data, err := k.blobs.Get(ctx, saved.ID)
	if errors.Is(err, ports.ErrAttachmentNotFound) {
		return ports.AttachmentTranscript{}, ports.Transcript{}, false, nil
	}
	if err != nil {
		return ports.AttachmentTranscript{}, ports.Transcript{}, false, fmt.Errorf("attachment: %w", err)
	}
	t, err := DecodeTranscript(data)
	if err != nil {
		// A blob that does not decode is transcribed again.
		return ports.AttachmentTranscript{}, ports.Transcript{}, false, nil //nolint:nilerr // see above
	}
	return *saved, t, true, nil
}

// keepTranscript stores blob, unless nil (kept is already stored), and
// holds the transcript with the bytes it was made of, unless they hold one
// already (made meanwhile by another call): that one is kept, and the new
// blob deleted unless held or referenced. Removed meanwhile, the bytes get
// none: attachment.not_found.
func (k *Keeper) keepTranscript(ctx context.Context, ref ports.AttachmentRef, kept ports.AttachmentTranscript, t ports.Transcript, blob []byte) (ports.AttachmentPart, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if blob != nil {
		id, err := k.blobs.Put(ctx, blob)
		if err != nil {
			return ports.AttachmentPart{}, fmt.Errorf("attachment: %w", err)
		}
		kept.ID = id
	}
	h := k.held[ref.ID]
	if h != nil && h.part.Transcript == nil {
		h.part.Transcript = &kept
		h.part.Duration = t.Duration
		h.part.TextBytes = int64(len(RenderTranscript(t)))
		return h.named(ref.Name), nil
	}
	if h != nil && h.part.Transcript.ID == kept.ID {
		return h.named(ref.Name), nil
	}
	referenced, err := k.referenced(ctx)
	if h != nil {
		if err == nil {
			_ = k.delete(ctx, k.unreferenced(referenced, kept.ID))
		}
		// The transcript held is kept; a blob not deleted is left to the sweep.
		return h.named(ref.Name), nil
	}
	if err != nil {
		return ports.AttachmentPart{}, err
	}
	if err := k.delete(ctx, k.unreferenced(referenced, kept.ID)); err != nil {
		return ports.AttachmentPart{}, err
	}
	return ports.AttachmentPart{}, refuse(errcode.AttachmentNotFound, "id", ref.ID)
}
