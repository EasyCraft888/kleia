package artifact_test

import (
	"testing"

	"github.com/easycraft/kleia/internal/domain/artifact"
	"github.com/easycraft/kleia/internal/ports"
)

func TestKindOf(t *testing.T) {
	cases := map[string]ports.ArtifactKind{
		"report.html": ports.ArtifactPage,
		"report.HTM":  ports.ArtifactPage,
		"budget.xlsx": ports.ArtifactSpreadsheet,
		"letter.docx": ports.ArtifactDocument,
		"deck.pptx":   ports.ArtifactPresentation,
	}
	for name, want := range cases {
		if got, ok := artifact.KindOf(name); !ok || got != want {
			t.Errorf("%s: %q %v, want %q", name, got, ok, want)
		}
	}
	for _, name := range []string{"notes.txt", "report", "archive.html.zip"} {
		if got, ok := artifact.KindOf(name); ok {
			t.Errorf("%s: kind %q", name, got)
		}
	}
}

func TestCandidate(t *testing.T) {
	cases := []struct {
		name    string
		attempt int
		want    string
	}{
		{"report.html", 1, "report.html"},
		{"report.html", 2, "report (2).html"},
		{"report.html", 3, "report (3).html"},
		{"my.report.html", 2, "my.report (2).html"},
		{"page", 2, "page (2)"},
	}
	for _, test := range cases {
		if got := artifact.Candidate(test.name, test.attempt); got != test.want {
			t.Errorf("Candidate(%q, %d) = %q, want %q", test.name, test.attempt, got, test.want)
		}
	}
}

func TestExternalReferenceFindsEveryResource(t *testing.T) {
	cases := map[string]string{
		`<script src="https://cdn.example.com/chart.js"></script>`:                      "https://cdn.example.com/chart.js",
		`<link rel="stylesheet" href="//fonts.example.com/inter.css">`:                  "//fonts.example.com/inter.css",
		`<link rel="icon" href="http://example.com/favicon.ico">`:                       "http://example.com/favicon.ico",
		`<link rel="preload" as="font" href="https://example.com/a.woff2">`:             "https://example.com/a.woff2",
		`<link rel="modulepreload" href="https://example.com/m.js">`:                    "https://example.com/m.js",
		`<link rel="manifest" href="https://example.com/app.webmanifest">`:              "https://example.com/app.webmanifest",
		`<link rel="Shortcut Icon" href="https://example.com/i.png">`:                   "https://example.com/i.png",
		`<img src="HTTPS://img.example.com/a.png">`:                                     "HTTPS://img.example.com/a.png",
		`<img srcset="a.png 1x, https://img.example.com/b.png 2x">`:                     "https://img.example.com/b.png",
		`<img srcset="data:image/png;base64,AAAA 1x,https://img.example.com/b.png 2x">`: "https://img.example.com/b.png",
		`<picture><source srcset="https://img.example.com/c.webp"></picture>`:           "https://img.example.com/c.webp",
		`<video poster="https://example.com/p.jpg"></video>`:                            "https://example.com/p.jpg",
		`<video><source src="https://example.com/v.mp4"></video>`:                       "https://example.com/v.mp4",
		`<audio src="https://example.com/a.mp3"></audio>`:                               "https://example.com/a.mp3",
		`<video><track src="https://example.com/t.vtt"></video>`:                        "https://example.com/t.vtt",
		`<object data="https://example.com/o.swf"></object>`:                            "https://example.com/o.swf",
		`<embed src="https://example.com/e.pdf">`:                                       "https://example.com/e.pdf",
		`<iframe src="https://tracker.example.com/pixel"></iframe>`:                     "https://tracker.example.com/pixel",
		`<svg><image href="https://example.com/s.png"/></svg>`:                          "https://example.com/s.png",
		`<svg><image xlink:href="https://example.com/x.png"/></svg>`:                    "https://example.com/x.png",
		`<svg><use href="https://example.com/sprite.svg#i"/></svg>`:                     "https://example.com/sprite.svg#i",
		`<style>body { background: url(http://img.example.com/bg.png) }</style>`:        "http://img.example.com/bg.png",
		`<style>body { background: url( "https://e.example.com/q.png" ) }</style>`:      "https://e.example.com/q.png",
		`<style>@import "https://example.com/base.css";</style>`:                        "https://example.com/base.css",
		`<style>@import url('//example.com/base.css');</style>`:                         "//example.com/base.css",
		`<div style="background-image: url('https://example.com/d.png')"></div>`:        "https://example.com/d.png",
		`<img src=" https://example.com/space.png ">`:                                   "https://example.com/space.png",
		`<img src="ht&#9;tps://example.com/tab.png">`:                                   "ht\ttps://example.com/tab.png",
		`<img src="\\example.com/back.png">`:                                            `\\example.com/back.png`,
		`<body background="https://example.com/bg.gif"></body>`:                         "https://example.com/bg.gif",
		`<input type="image" src="https://example.com/button.png">`:                     "https://example.com/button.png",
	}
	for page, want := range cases {
		got, found := artifact.ExternalReference(page)
		if !found || got != want {
			t.Errorf("%s: %q %v, want %q", page, got, found, want)
		}
	}
}

func TestExternalReferenceAllowsWhatLoadsNothing(t *testing.T) {
	for _, page := range []string{
		`<a href="https://example.com">Site</a>`,
		`<form action="https://example.com/send"><button>Send</button></form>`,
		`<link rel="canonical" href="https://example.com/page">`,
		`<link rel="alternate" href="https://example.com/feed.xml">`,
		`<img src="data:image/png;base64,iVBORw0KGgo=">`,
		`<img src="blob:abc">`,
		`<img src="images/a.png">`,
		`<img src="/a.png">`,
		`<svg><use href="#icon"/></svg>`,
		`<style>body { background: url(data:image/png;base64,AAAA) } /* url(https://example.com/old.png) */</style>`,
		`<p>Read https://example.com and url(https://example.com/x.png) in the text</p>`,
		`<script>const address = "https://example.com/data.json"</script>`,
		`<div data-src="https://example.com/lazy.png"></div>`,
		`<!-- <img src="https://example.com/commented.png"> -->`,
		``,
	} {
		if got, found := artifact.ExternalReference(page); found {
			t.Errorf("%s: refused for %q", page, got)
		}
	}
}

func TestHash(t *testing.T) {
	if got := artifact.Hash([]byte("abc")); got != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Errorf("hash %s", got)
	}
}
