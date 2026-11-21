// Package cassette enregistre et rejoue des réponses HTTP réelles des
// fournisseurs de modèles, pour tester les adaptateurs sans réseau.
//
// Par défaut, le transport rejoue la cassette (aucun accès réseau). Avec la
// variable d'environnement KLEIA_RECORD=1, il envoie la vraie requête, puis
// enregistre la réponse dans la cassette. Les en-têtes d'authentification ne
// sont jamais enregistrés.
package cassette

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// RecordEnv est la variable d'environnement qui active l'enregistrement.
const RecordEnv = "KLEIA_RECORD"

// Recording indique si les tests doivent enregistrer de nouvelles cassettes.
func Recording() bool {
	return os.Getenv(RecordEnv) == "1"
}

// Transport rejoue ou enregistre une cassette.
type Transport struct {
	Path string            // fichier de la cassette (.cassette)
	Real http.RoundTripper // transport réel, pour l'enregistrement ; nil : http.DefaultTransport
}

// RoundTrip implémente http.RoundTripper.
func (t *Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	if Recording() {
		return t.record(req)
	}
	return t.replay(req)
}

func (t *Transport) replay(req *http.Request) (*http.Response, error) {
	data, err := os.ReadFile(t.Path)
	if err != nil {
		return nil, fmt.Errorf("cassette : %w (enregistrer avec %s=1)", err, RecordEnv)
	}
	header, body, ok := bytes.Cut(data, []byte("\n\n"))
	if !ok {
		return nil, errors.New("cassette : format invalide")
	}
	var status int
	var contentType string
	if _, err := fmt.Sscanf(string(header), "HTTP %d %s", &status, &contentType); err != nil {
		return nil, fmt.Errorf("cassette : en-tête invalide : %w", err)
	}
	return &http.Response{
		StatusCode:    status,
		Status:        strconv.Itoa(status) + " " + http.StatusText(status),
		Header:        http.Header{"Content-Type": []string{contentType}},
		Body:          io.NopCloser(bytes.NewReader(body)),
		ContentLength: int64(len(body)),
		Request:       req,
		Proto:         "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
	}, nil
}

func (t *Transport) record(req *http.Request) (*http.Response, error) {
	real := t.Real
	if real == nil {
		real = http.DefaultTransport
	}
	var reqBody []byte
	if req.Body != nil {
		reqBody, _ = io.ReadAll(req.Body)
		req.Body = io.NopCloser(bytes.NewReader(reqBody))
	}
	resp, err := real.RoundTrip(req)
	if err != nil {
		return nil, fmt.Errorf("cassette : %w", err)
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		return nil, fmt.Errorf("cassette : %w", err)
	}
	contentType, _, _ := strings.Cut(resp.Header.Get("Content-Type"), ";")
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	if err := os.MkdirAll(filepath.Dir(t.Path), 0o750); err != nil {
		return nil, fmt.Errorf("cassette : %w", err)
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "HTTP %d %s\n\n", resp.StatusCode, contentType)
	b.Write(body)
	if err := os.WriteFile(t.Path, b.Bytes(), 0o600); err != nil {
		return nil, fmt.Errorf("cassette : %w", err)
	}
	if err := writeRequest(strings.TrimSuffix(t.Path, ".cassette")+".request.json", req, reqBody); err != nil {
		return nil, err
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	return resp, nil
}

// writeRequest garde la requête envoyée, sans authentification, pour relecture.
func writeRequest(path string, req *http.Request, body []byte) error {
	var pretty bytes.Buffer
	if json.Indent(&pretty, body, "", "  ") != nil {
		pretty.Reset()
		pretty.Write(body)
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "%s %s\n", req.Method, req.URL.Path)
	w := bufio.NewWriter(&b)
	_, _ = w.Write(pretty.Bytes())
	_ = w.Flush()
	if err := os.WriteFile(path, b.Bytes(), 0o600); err != nil {
		return fmt.Errorf("cassette : %w", err)
	}
	return nil
}
