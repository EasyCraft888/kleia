package main

import (
	"context"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/docrouter"
	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

const docx = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"

// chosen are the settings of a user who reads documents with the toolkit.
func chosen() ports.Settings {
	var settings ports.Settings
	settings.Documents.Provider = ports.KleiaToolkit
	return settings
}

// notConfigured checks err is document_analysis.not_configured {type}.
func notConfigured(t *testing.T, err error, documentType string) {
	t.Helper()
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.DocumentAnalysisNotConfigured || coded.Params["type"] != documentType {
		t.Errorf("Extract failed with %v, want document_analysis.not_configured {type: %s}", err, documentType)
	}
}

// The toolkit's module reads the documents of the types it supports once
// the user chose it, at start and on every change of the settings, at the
// toolkit endpoint of the settings: on loopback with no consent; moved to
// another host it is remote and reads nothing until consented; trusted, it
// reads again with no consent.
func TestDocumentAnalysisFollowsTheChoiceTheConsentAndTheEndpoint(t *testing.T) {
	var hosts []string
	toolkit := func(endpoint ports.ToolkitSettings) docrouter.Module {
		return docrouter.Module{
			ID: ports.KleiaToolkit, Remote: endpoint.LeavesMachine(),
			Supports: func(documentType ports.DocumentType) bool { return documentType != ports.DocumentOther },
			Extract: func(context.Context, []byte, string) (ports.ExtractedText, error) {
				address, err := url.Parse(endpoint.BaseURL())
				if err != nil {
					return ports.ExtractedText{}, err
				}
				hosts = append(hosts, address.Host)
				return ports.ExtractedText{Text: "toolkit text"}, nil
			},
		}
	}
	analysis, err := newDocumentAnalysis(ports.Settings{}, toolkit)
	if err != nil {
		t.Fatal(err)
	}
	// read checks whether the toolkit reads a PDF.
	read := func(reads bool) {
		t.Helper()
		got, err := analysis.Extract(context.Background(), nil, "application/pdf")
		if !reads {
			notConfigured(t, err, "pdf")
		} else if err != nil || got.Module != ports.KleiaToolkit {
			t.Errorf("Extract = %+v, %v, want the toolkit", got, err)
		}
	}
	read(false)
	_, err = analysis.Extract(context.Background(), nil, docx)
	notConfigured(t, err, "office")

	settings := chosen()
	analysis.settingsSaved(settings)
	for _, mediaType := range []string{"application/pdf", docx, "image/png", ports.EPUBMediaType} {
		if got, err := analysis.Extract(context.Background(), nil, mediaType); err != nil || got.Module != ports.KleiaToolkit {
			t.Errorf("Extract(%s) = %+v, %v once chosen, want the toolkit", mediaType, got, err)
		}
	}
	_, err = analysis.Extract(context.Background(), nil, "text/plain")
	notConfigured(t, err, "other")

	settings.Toolkit = ports.ToolkitSettings{URL: "http://toolkit.team.example:8765"}
	analysis.settingsSaved(settings)
	read(false)
	settings.Toolkit.Trusted = true
	analysis.settingsSaved(settings)
	read(true)
	settings.Toolkit.Trusted = false
	settings.Documents.ConsentedAt = map[string]time.Time{ports.KleiaToolkit: time.Now()}
	analysis.settingsSaved(settings)
	read(true)
	settings.Documents.Provider = ""
	analysis.settingsSaved(settings)
	read(false)

	want := []string{"127.0.0.1:8765", "127.0.0.1:8765", "127.0.0.1:8765", "127.0.0.1:8765", "toolkit.team.example:8765", "toolkit.team.example:8765"}
	if fmt.Sprint(hosts) != fmt.Sprint(want) {
		t.Errorf("the toolkit was reached on %v, want %v", hosts, want)
	}
}

// The section shows the types the toolkit's real module reads, and
// choosing the toolkit there rebuilds the gate.
func TestDocumentAnalysisServiceShowsTheToolkit(t *testing.T) {
	analysis, err := newDocumentAnalysis(ports.Settings{}, documentToolkit(toolkitgrpc.New(toolkitgrpc.Options{})))
	if err != nil {
		t.Fatal(err)
	}
	store := yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml"))
	if _, err := store.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	saved := 0
	service := analysis.service(store, func(ports.Settings) { saved++ })
	view := service.View()
	if view.Provider != "" || view.Remote || !slices.Equal(view.Types, []string{"pdf", "image", "office", "ebook"}) {
		t.Errorf("the section shows %+v, want no reader, the toolkit on this computer, reading pdf, image, office and ebook", view)
	}
	_, err = analysis.Extract(context.Background(), []byte("%PDF-1.7\n"), "application/pdf")
	notConfigured(t, err, "pdf")
	if err := service.SetProvider(ports.KleiaToolkit); err != nil {
		t.Fatal(err)
	}
	if saved != 1 || service.View().Provider != ports.KleiaToolkit {
		t.Errorf("after the choice: %d saves followed, view %+v", saved, service.View())
	}
	// The gate was rebuilt: a type the toolkit does not read stays not
	// configured, and nothing is sent.
	_, err = analysis.Extract(context.Background(), nil, "text/plain")
	notConfigured(t, err, "other")
}

// A module registered wrong fails the start.
func TestDocumentAnalysisRefusesAModuleWithoutExtraction(t *testing.T) {
	_, err := newDocumentAnalysis(ports.Settings{}, func(ports.ToolkitSettings) docrouter.Module {
		return docrouter.Module{ID: ports.KleiaToolkit}
	})
	if err == nil {
		t.Error("a module with no extraction was accepted")
	}
}
