package anthropic_test

import (
	"encoding/json"
	"net/http"
	"reflect"
	"testing"

	"github.com/easycraft/kleia/internal/modules/providers/anthropic"
	"github.com/easycraft/kleia/internal/ports"
)

// imagesMessage is a message as the agent resolves it: each image after
// its file-name label, in the order the user attached them.
var imagesMessage = ports.Message{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{
	ports.TextPart{Text: "Compare them"},
	ports.TextPart{Text: "[image: holiday.jpg]"},
	ports.ImagePart{MediaType: "image/jpeg", Data: []byte("jpeg-bytes")},
	ports.TextPart{Text: "[image: photo.png]"},
	ports.ImagePart{MediaType: "image/png", Data: []byte("png-bytes")},
}}

// Each image is an image block with its base64 source, after its label,
// in order: the messages sent are the hand-written fixture.
func TestImagesAreSentAsImageBlocks(t *testing.T) {
	s := newServer(t, http.StatusOK, fixture(t, "text.sse"))
	collect(t, newAdapter(t, s, anthropic.Config{}), ports.Request{Messages: []ports.Message{imagesMessage}})
	var want any
	if err := json.Unmarshal([]byte(fixture(t, "images_request.json")), &want); err != nil {
		t.Fatal(err)
	}
	if got := s.request(t)["messages"]; !reflect.DeepEqual(got, want) {
		b, _ := json.MarshalIndent(got, "", "  ")
		t.Errorf("messages sent:\n%s", b)
	}
}

func TestImageSideOfClaude(t *testing.T) {
	if c := anthropic.ModelCapabilities("claude-sonnet-5-5"); c.MaxImageSide != anthropic.MaxImageSide || c.MaxImageBytes != 5<<20 {
		t.Errorf("%+v", c)
	}
}

// A PDF read natively is a document block with its base64 source and its
// file name as title, after its label (E17-10).
func TestPDFsAreSentAsDocumentBlocks(t *testing.T) {
	s := newServer(t, http.StatusOK, fixture(t, "text.sse"))
	collect(t, newAdapter(t, s, anthropic.Config{}), ports.Request{Messages: []ports.Message{{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{
		ports.TextPart{Text: "Summarise it"},
		ports.TextPart{Text: "[pdf: report.pdf]"},
		ports.DocumentPart{Name: "report.pdf", MediaType: "application/pdf", Data: []byte("pdf-bytes")},
	}}}})
	var want any
	if err := json.Unmarshal([]byte(fixture(t, "pdf_request.json")), &want); err != nil {
		t.Fatal(err)
	}
	if got := s.request(t)["messages"]; !reflect.DeepEqual(got, want) {
		b, _ := json.MarshalIndent(got, "", "  ")
		t.Errorf("messages sent:\n%s", b)
	}
	if c := anthropic.ModelCapabilities("claude-sonnet-5-5"); c.MaxPDFPages != 100 || c.MaxPDFBytes != anthropic.MaxPDFBytes {
		t.Errorf("%+v", c)
	}
}
