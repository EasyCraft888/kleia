package openai_test

import (
	"encoding/json"
	"net/http"
	"os"
	"reflect"
	"testing"

	"github.com/easycraft/kleia/internal/modules/providers/openai"
	"github.com/easycraft/kleia/internal/ports"
)

// Each image is an image_url part holding a data: URL, after its label, in
// order: the messages sent are the hand-written fixture.
func TestImagesAreSentAsDataURLs(t *testing.T) {
	s := newServer(t, http.StatusOK, "lmstudio_text.sse")
	a, _ := openai.New(nil, openai.Config{BaseURL: s.URL})
	collect(t, a, ports.Request{Messages: []ports.Message{{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{
		ports.TextPart{Text: "Compare them"},
		ports.TextPart{Text: "[image: holiday.jpg]"},
		ports.ImagePart{MediaType: "image/jpeg", Data: []byte("jpeg-bytes")},
		ports.TextPart{Text: "[image: photo.png]"},
		ports.ImagePart{MediaType: "image/png", Data: []byte("png-bytes")},
	}}}})
	raw, err := os.ReadFile("testdata/images_request.json")
	if err != nil {
		t.Fatal(err)
	}
	var want any
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	if got := s.body["messages"]; !reflect.DeepEqual(got, want) {
		b, _ := json.MarshalIndent(got, "", "  ")
		t.Errorf("messages sent:\n%s", b)
	}
}

func TestImageSideOfOpenAICompatibleServers(t *testing.T) {
	if c := openai.DefaultCapabilities(); c.MaxImageSide != openai.MaxImageSide || openai.MaxImageSide != 2048 {
		t.Errorf("%+v", c)
	}
}

// A PDF read natively is a file part holding a data: URL and its file name,
// after its label (E17-10), as OpenRouter takes it.
func TestPDFsAreSentAsFileParts(t *testing.T) {
	s := newServer(t, http.StatusOK, "lmstudio_text.sse")
	a, _ := openai.New(nil, openai.Config{BaseURL: s.URL})
	collect(t, a, ports.Request{Messages: []ports.Message{{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{
		ports.TextPart{Text: "Summarise it"},
		ports.TextPart{Text: "[pdf: report.pdf]"},
		ports.DocumentPart{Name: "report.pdf", MediaType: "application/pdf", Data: []byte("pdf-bytes")},
	}}}})
	raw, err := os.ReadFile("testdata/pdf_request.json")
	if err != nil {
		t.Fatal(err)
	}
	var want any
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	if got := s.body["messages"]; !reflect.DeepEqual(got, want) {
		b, _ := json.MarshalIndent(got, "", "  ")
		t.Errorf("messages sent:\n%s", b)
	}
}
