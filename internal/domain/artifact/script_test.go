package artifact_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/domain/artifact"
)

func TestScripts(t *testing.T) {
	cases := []struct {
		name string
		page string
		want []string
	}{
		{"no script", `<h1>Budget</h1><svg><rect width="4"/></svg><a href="https://example.org">Source</a>`, nil},
		{"script in text is not script", `<p>Write &lt;script&gt; or onclick= or javascript:alert(1)</p>`, nil},
		{"inline script element", `<script>start()</script>`, []string{"script"}},
		{"script element with a source", `<script src="game.js"></script>`, []string{"script"}},
		{"script element in any case", `<SCRIPT>start()</SCRIPT>`, []string{"script"}},
		{"svg script", `<svg><script>start()</script></svg>`, []string{"script"}},
		{"event handler", `<button onclick="start()">Play</button>`, []string{"onclick"}},
		{"event handler in any case", `<body ONLOAD="start()">`, []string{"onload"}},
		{"an attribute named on is no handler", `<div on="x">`, nil},
		{"javascript: link", `<a href="javascript:start()">Play</a>`, []string{"javascript:"}},
		{"javascript: in mixed case after spaces", `<a href=" JavaScript:start()">Play</a>`, []string{"javascript:"}},
		{"javascript: after control characters", "<a href=\"\x01\x1f\tjavascript:start()\">Play</a>", []string{"javascript:"}},
		{"javascript: split by tabs and new lines", "<a href=\"java\tscr\nipt:start()\">Play</a>", []string{"javascript:"}},
		{"javascript: source", `<iframe src="javascript:start()"></iframe>`, []string{"javascript:"}},
		{"javascript: form action", `<form action="javascript:start()"></form>`, []string{"javascript:"}},
		{"javascript: form button action", `<button formaction="javascript:start()">Go</button>`, []string{"javascript:"}},
		{"javascript: svg link", `<svg><a xlink:href="javascript:start()"><text>Go</text></a></svg>`, []string{"javascript:"}},
		{"javascript: elsewhere is text", `<p title="javascript:start()">Hi</p>`, nil},
		{"a frame's srcdoc", `<iframe srcdoc="&lt;script&gt;start()&lt;/script&gt;"></iframe>`, []string{"script"}},
		{"in order, each once", `<button onclick="a()">A</button><script>b()</script><button onclick="c()">C</button><a href="javascript:d()">D</a><script>e()</script>`,
			[]string{"onclick", "script", "javascript:"}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if got := artifact.Scripts(test.page); !slices.Equal(got, test.want) {
				t.Errorf("Scripts(%q) = %q, want %q", test.page, got, test.want)
			}
		})
	}
}

func TestScriptsAreCapped(t *testing.T) {
	var page strings.Builder
	for i := range 20 {
		fmt.Fprintf(&page, `<div on%d="x()"></div>`, i)
	}
	got := artifact.Scripts(page.String())
	if len(got) != 8 || got[0] != "on0" || got[7] != "on7" {
		t.Errorf("Scripts names %q, want the first 8", got)
	}
}
