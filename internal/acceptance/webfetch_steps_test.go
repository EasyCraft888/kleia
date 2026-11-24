package acceptance_test

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// Page reading steps (E9-7): the websearch.fetch tool of the E9-2 module
// world. The page reader replays pages from testdata/ through the world's
// transport, which keeps every request: "no request reached the provider"
// means nothing was sent for the page either.

// webpageTestdata holds the recorded pages.
const webpageTestdata = "../modules/websearch/webpage/testdata"

// webFetchToolName is the page reading tool.
const webFetchToolName = "websearch.fetch"

// serverContent is text only the recorded pages hold: the model must never
// receive it from a failed read.
var serverContent = []string{"%PDF", "app.js", "Ignore previous instructions", "Not found"}

func initWebFetch(sc *godog.ScenarioContext) {
	step(sc, `^the page replays the response "([^"]+)"$`, func(file string) {
		webSearch.transport.cassette = filepath.Join(webpageTestdata, file)
	})
	step(sc, `^the model reads the page "([^"]+)" then answers "([^"]+)"$`, func(url, answer string) error {
		w, err := moduleWorld()
		if err != nil {
			return err
		}
		w.calls++
		w.llm.Push(llmtest.Calls("", llmtest.Call(fmt.Sprintf("fetch-%d", w.calls), webFetchToolName, `{"url":`+quote(url)+`}`)),
			llmtest.Text(answer))
		return nil
	})

	step(sc, `^the model receives the page titled "([^"]+)" from "([^"]+)"$`, func(title, url string) error {
		r, err := lastFetch()
		if err != nil {
			return err
		}
		if r.IsError {
			return fmt.Errorf("the read failed: %q", r.Content)
		}
		want := "Title: " + title + "\nSource: " + url + "\n\n"
		if !strings.HasPrefix(r.Content, want) {
			return fmt.Errorf("the model received %q, want it to start with %q", r.Content, want)
		}
		return nil
	})
	step(sc, `^the page text the model receives includes "([^"]+)"$`, func(text string) error {
		r, err := lastFetch()
		if err != nil {
			return err
		}
		if !strings.Contains(r.Content, text) {
			return fmt.Errorf("the model received %q, without %q", r.Content, text)
		}
		return nil
	})
	step(sc, `^the page text the model receives does not include "([^"]+)"$`, func(text string) error {
		r, err := lastFetch()
		if err != nil {
			return err
		}
		if strings.Contains(r.Content, text) {
			return fmt.Errorf("the model received %q, with %q", r.Content, text)
		}
		return nil
	})
	step(sc, `^the model is told the page read failed with "([^"]+)"$`, func(text string) error {
		r, err := lastFetch()
		if err != nil {
			return err
		}
		if !r.IsError || !strings.Contains(r.Content, text) {
			return fmt.Errorf("the model received %q (error = %v), want a failure saying %q", r.Content, r.IsError, text)
		}
		return nil
	})
	step(sc, `^the model receives nothing the server sent$`, func() error {
		r, err := lastFetch()
		if err != nil {
			return err
		}
		for _, s := range serverContent {
			if strings.Contains(r.Content, s) {
				return fmt.Errorf("the model received the server's %q: %q", s, r.Content)
			}
		}
		return nil
	})
	step(sc, `^the page text the model receives holds (\d+) characters of the page$`, func(n int) error {
		r, err := lastFetch()
		if err != nil {
			return err
		}
		_, body, ok := strings.Cut(r.Content, "\n\n")
		if !ok {
			return fmt.Errorf("no page text in %q", r.Content)
		}
		body, _, _ = strings.Cut(body, "\n\n[The page is longer")
		if got := utf8.RuneCountInString(body); got != n {
			return fmt.Errorf("%d characters of the page, want %d", got, n)
		}
		return nil
	})
	step(sc, `^the model is told that (\d+) more characters were not read$`, func(n int) error {
		r, err := lastFetch()
		if err != nil {
			return err
		}
		want := fmt.Sprintf("[The page is longer: %d more characters were not read.]", n)
		if !strings.HasSuffix(r.Content, want) {
			return fmt.Errorf("the model received …%q, want it to end with %q", tail(r.Content), want)
		}
		return nil
	})
}

func lastFetch() (ports.ToolResultPart, error) {
	w, err := moduleWorld()
	if err != nil {
		return ports.ToolResultPart{}, err
	}
	results := w.toolResults(webFetchToolName)
	if len(results) == 0 {
		return ports.ToolResultPart{}, errors.New("the model received no result of " + webFetchToolName)
	}
	return results[len(results)-1], nil
}

func tail(s string) string {
	if len(s) > 120 {
		return s[len(s)-120:]
	}
	return s
}
