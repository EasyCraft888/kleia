package toolkithttp

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/easycraft/kleia/internal/gateway"
)

// HealthPath is the gateway's one HTTP route.
const HealthPath = "/health"

// The statuses of the answer.
const (
	statusOK   = "ok"
	statusDown = "down"
)

// Source is what the route reports: the gateway's core.
type Source interface {
	Health(ctx context.Context) gateway.Health
}

// answer is the body of GET /health. It names the upstreams and nothing
// else: no address, no version, no reason.
type answer struct {
	// Status is "ok" when every upstream answers, "down" otherwise.
	Status string `json:"status"`
	// Upstreams is each upstream's status, by name.
	Upstreams map[string]string `json:"upstreams"`
}

// Handler serves GET (and HEAD) /health: 200 when the gateway and every
// upstream answer, 503 when one does not, with the JSON answer either
// way. It serves nothing else, by design (see the package): any other
// path is 404, any other method 405.
func Handler(source Source) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != HealthPath {
			http.NotFound(writer, request)
			return
		}
		if request.Method != http.MethodGet && request.Method != http.MethodHead {
			writer.Header().Set("Allow", "GET, HEAD")
			writer.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		health := source.Health(request.Context())
		body := answer{Status: status(health.Healthy), Upstreams: make(map[string]string, len(health.Upstreams))}
		for _, upstream := range health.Upstreams {
			body.Upstreams[upstream.Name] = status(upstream.Healthy)
		}
		writer.Header().Set("Content-Type", "application/json")
		writer.Header().Set("Cache-Control", "no-store")
		if !health.Healthy {
			writer.WriteHeader(http.StatusServiceUnavailable)
		}
		if request.Method == http.MethodHead {
			return
		}
		_ = json.NewEncoder(writer).Encode(body)
	})
}

func status(healthy bool) string {
	if healthy {
		return statusOK
	}
	return statusDown
}

// NewServer is the HTTP server of the route, served on the health port.
// A request carries no body worth reading: its headers and the answer
// are bounded in time and size.
func NewServer(source Source) *http.Server {
	return &http.Server{
		Handler:           Handler(source),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
}
