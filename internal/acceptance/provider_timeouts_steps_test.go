package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/modules/providers/modelhttp"
)

// Steps of the model clients that give up on a provider sending nothing in
// time (F1-3), on the providers world (provider_steps_test.go).
//
// The real adapter goes through the model client's watchdog
// (modelhttp.Transport) around the in-memory provider. The scenarios shorten
// the time without data to a few hundred milliseconds; a stalling provider
// waits on the request's context, so the watchdog is what ends it.

// builtClient is the model client the application builds, read by the check
// of its fixed waits.
var builtClient *http.Client

func initProviderTimeouts(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		builtClient = nil
		return ctx, nil
	})

	step(sc, `^the model client gives up after (\d+) milliseconds without data$`, func(milliseconds int) {
		providers.inactivity = time.Duration(milliseconds) * time.Millisecond
	})
	step(sc, `^the provider accepts the request then sends nothing$`, func() {
		providers.transport.responses = []replay{{hang: true}}
	})
	step(sc, `^the provider sends one text chunk then stops$`, func() error {
		format, err := streamFormat(providers.adapter)
		if err != nil {
			return err
		}
		providers.transport.responses = []replay{{stallAfter: format.chunks([]string{"Hel"}, false)[0]}}
		return nil
	})
	step(sc, `^the provider sends (\d+) chunks (\d+) milliseconds apart$`, func(count, milliseconds int) error {
		format, err := streamFormat(providers.adapter)
		if err != nil {
			return err
		}
		texts := make([]string, 0, count)
		for index := 1; index <= count; index++ {
			texts = append(texts, strconv.Itoa(index))
		}
		providers.transport.responses = []replay{{
			paced: format.chunks(texts, true),
			gap:   time.Duration(milliseconds) * time.Millisecond,
		}}
		return nil
	})
	step(sc, `^connecting to the provider times out$`, func() {
		// What the dialer returns when the connection is not made within its
		// timeout: a net.Error whose Timeout() is true.
		providers.transport.responses = []replay{{err: &net.OpError{Op: "dial", Net: "tcp", Err: os.ErrDeadlineExceeded}}}
	})

	step(sc, `^the application builds its model client$`, func() {
		builtClient = modelhttp.NewClient()
	})
	step(sc, `^a model client waits (\d+) seconds to connect and (\d+) seconds for data, with no overall limit$`,
		func(connectSeconds, dataSeconds int) error {
			if builtClient == nil {
				return errors.New("no model client built")
			}
			connect := time.Duration(connectSeconds) * time.Second
			data := time.Duration(dataSeconds) * time.Second
			if modelhttp.ConnectTimeout != connect || modelhttp.InactivityTimeout != data {
				return fmt.Errorf("waits %s to connect and %s for data, expected %s and %s",
					modelhttp.ConnectTimeout, modelhttp.InactivityTimeout, connect, data)
			}
			if builtClient.Timeout != 0 {
				return fmt.Errorf("overall limit %s, expected none", builtClient.Timeout)
			}
			watchdog, ok := builtClient.Transport.(*modelhttp.Transport)
			if !ok {
				return fmt.Errorf("transport %T, expected the model client's watchdog", builtClient.Transport)
			}
			if watchdog.Inactivity != data {
				return fmt.Errorf("the watchdog waits %s for data, expected %s", watchdog.Inactivity, data)
			}
			inner, ok := watchdog.Inner.(*http.Transport)
			if !ok {
				return fmt.Errorf("inner transport %T, expected an *http.Transport", watchdog.Inner)
			}
			if inner.TLSHandshakeTimeout != connect {
				return fmt.Errorf("TLS handshake limited to %s, expected %s", inner.TLSHandshakeTimeout, connect)
			}
			if inner.ResponseHeaderTimeout != 0 {
				return fmt.Errorf("headers limited to %s: the wait for data covers them", inner.ResponseHeaderTimeout)
			}
			return nil
		})
}

// sseFormat writes a streamed text answer in a provider's format.
type sseFormat struct {
	start string              // before the first text chunk
	text  func(string) string // one text chunk
	end   string              // after the last chunk of a complete answer
}

func streamFormat(adapter string) (sseFormat, error) {
	switch adapter {
	case adapterAnthropic:
		return sseFormat{
			start: "event: message_start\n" +
				`data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"claude-opus-5-5","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":12,"output_tokens":1}}}` + "\n\n" +
				"event: content_block_start\n" +
				`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}` + "\n\n",
			text: func(text string) string {
				return "event: content_block_delta\n" +
					`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":` + strconv.Quote(text) + `}}` + "\n\n"
			},
			end: "event: content_block_stop\n" +
				`data: {"type":"content_block_stop","index":0}` + "\n\n" +
				"event: message_delta\n" +
				`data: {"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":7}}` + "\n\n" +
				"event: message_stop\n" +
				`data: {"type":"message_stop"}` + "\n\n",
		}, nil
	case adapterOpenAI:
		return sseFormat{
			text: func(text string) string {
				return `data: {"id":"chatcmpl-1","object":"chat.completion.chunk","model":"qwen3-8b","choices":[{"index":0,"delta":{"content":` +
					strconv.Quote(text) + `},"finish_reason":null}]}` + "\n\n"
			},
			end: `data: {"id":"chatcmpl-1","object":"chat.completion.chunk","model":"qwen3-8b","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":9,"completion_tokens":3,"total_tokens":12}}` + "\n\n" +
				"data: [DONE]\n\n",
		}, nil
	default:
		return sseFormat{}, errors.New("no adapter configured in the scenario")
	}
}

// chunks writes one network chunk per text: the first carries the start of
// the answer, the last its end when the answer is complete.
func (format sseFormat) chunks(texts []string, complete bool) [][]byte {
	chunks := make([][]byte, 0, len(texts))
	for index, text := range texts {
		var chunk strings.Builder
		if index == 0 {
			chunk.WriteString(format.start)
		}
		chunk.WriteString(format.text(text))
		if complete && index == len(texts)-1 {
			chunk.WriteString(format.end)
		}
		chunks = append(chunks, []byte(chunk.String()))
	}
	return chunks
}

// streamingResponse is a provider's streamed answer, sent as body reads it.
func streamingResponse(request *http.Request, body io.ReadCloser) *http.Response {
	return &http.Response{
		StatusCode: http.StatusOK, Status: "200 OK",
		Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: body, ContentLength: -1,
		Request: request, Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
	}
}

// stallingBody streams pending, then the paced chunks gap apart and ends;
// without paced chunks, it then sends nothing more until the request is
// cancelled.
type stallingBody struct {
	ctx     context.Context //nolint:containedctx // the request's context, which ends the stall
	pending []byte
	paced   [][]byte
	gap     time.Duration
	started bool
}

func (body *stallingBody) Read(buffer []byte) (int, error) {
	if len(body.pending) == 0 && len(body.paced) > 0 {
		if body.started {
			timer := time.NewTimer(body.gap)
			select {
			case <-timer.C:
			case <-body.ctx.Done():
				timer.Stop()
				return 0, body.ctx.Err() //nolint:wrapcheck // what a cancelled connection returns
			}
		}
		body.started = true
		body.pending, body.paced = body.paced[0], body.paced[1:]
	}
	if len(body.pending) > 0 {
		count := copy(buffer, body.pending)
		body.pending = body.pending[count:]
		return count, nil
	}
	if body.paced != nil {
		return 0, io.EOF
	}
	<-body.ctx.Done()
	return 0, body.ctx.Err() //nolint:wrapcheck // what a cancelled connection returns
}

func (*stallingBody) Close() error { return nil }
