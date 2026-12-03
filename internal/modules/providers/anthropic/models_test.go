package anthropic_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	sdk "github.com/anthropics/anthropic-sdk-go/v2"

	"github.com/easycraft/kleia/internal/modules/providers/anthropic"
	"github.com/easycraft/kleia/internal/ports"
)

func listing(t *testing.T, status int, body string) *anthropic.Adapter {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("X-Api-Key") + strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if r.URL.Path != "/v1/models" || key != "sk-ant-test" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	a, err := anthropic.New(secrets{"provider/anthropic": "sk-ant-test"}, anthropic.Config{APIKey: "provider/anthropic", BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestListModels(t *testing.T) {
	a := listing(t, http.StatusOK, `{"data":[{"id":"claude-opus-5-5","type":"model"},{"id":"claude-sonnet-5-5","type":"model"}],"has_more":false}`)
	got, err := a.ListModels(context.Background())
	if err != nil || !slices.Equal(got, []string{"claude-opus-5-5", "claude-sonnet-5-5"}) {
		t.Errorf("ListModels = %v, %v", got, err)
	}
}

func TestListModelsRefused(t *testing.T) {
	a := listing(t, http.StatusUnauthorized, `{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`)
	_, err := a.ListModels(context.Background())
	var apiErr *sdk.Error
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusUnauthorized {
		t.Errorf("err = %v", err)
	}
	a, _ = anthropic.New(secrets{}, anthropic.Config{APIKey: "provider/anthropic"})
	if _, err := a.ListModels(context.Background()); err == nil {
		t.Error("listed without a key")
	}
}

// The deadline of the listing (catalog.ListTimeout) is a timeout of the
// provider, as for the OpenAI-compatible listing (F1-4).
func TestListModelsTimeout(t *testing.T) {
	adapter := listing(t, http.StatusOK, `{"data":[],"has_more":false}`)
	expired, cancel := context.WithDeadline(context.Background(), time.Unix(0, 0))
	t.Cleanup(cancel)
	_, err := adapter.ListModels(expired)
	var named *ports.ModelError
	if !errors.As(err, &named) || !errors.Is(err, ports.ErrModelTimeout) {
		t.Errorf("err = %v, want a model timeout", err)
	}
	cancelled, stop := context.WithCancel(context.Background())
	stop()
	if _, err := adapter.ListModels(cancelled); !errors.Is(err, context.Canceled) || errors.Is(err, ports.ErrModelTimeout) {
		t.Errorf("cancelled: %v", err)
	}
}
