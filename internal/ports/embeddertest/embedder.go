// Package embeddertest provides a deterministic fake embedder for tests.
//
// A text's vector is a bag of hashed words: each word, lowercased and
// stripped of accents, adds one to a dimension chosen by its hash, then the
// vector is normalised. The same text always gives the same vector, and two
// texts that share words are closer than two texts that share none, so a
// search over fake vectors behaves like a (crude) semantic search.
package embeddertest

import (
	"context"
	"fmt"
	"hash/fnv"
	"math"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/easycraft/kleia/internal/ports"
)

// DefaultModel is the model the fake announces when none is given.
var DefaultModel = ports.EmbeddingModel{ID: "fake-embedder", Dimensions: 64}

// Call is a batch the fake received.
type Call struct {
	Purpose ports.EmbedPurpose
	Texts   []string
}

// Embedder is a deterministic fake ports.Embedder. It is safe for
// concurrent use.
type Embedder struct {
	model ports.EmbeddingModel

	mu    sync.Mutex
	err   error
	calls []Call
}

// New returns a fake embedder for model; a zero model is DefaultModel.
func New(model ports.EmbeddingModel) *Embedder {
	if model.ID == "" {
		model.ID = DefaultModel.ID
	}
	if model.Dimensions <= 0 {
		model.Dimensions = DefaultModel.Dimensions
	}
	return &Embedder{model: model}
}

// Model returns the announced model.
func (e *Embedder) Model() ports.EmbeddingModel { return e.model }

// Embed returns the fake vector of each text, or the failure set by Fail.
func (e *Embedder) Embed(ctx context.Context, purpose ports.EmbedPurpose, texts []string) ([][]float32, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("embeddertest: %w", err)
	}
	e.mu.Lock()
	e.calls = append(e.calls, Call{Purpose: purpose, Texts: append([]string(nil), texts...)})
	err := e.err
	e.mu.Unlock()
	if err != nil {
		return nil, fmt.Errorf("embeddertest: %w", err)
	}
	out := make([][]float32, len(texts))
	for i, t := range texts {
		out[i] = Vector(t, e.model.Dimensions)
	}
	return out, nil
}

// Fail makes every later call fail with err (wrapped); nil restores
// success.
func (e *Embedder) Fail(err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.err = err
}

// Calls returns the batches received so far, in order.
func (e *Embedder) Calls() []Call {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]Call(nil), e.calls...)
}

// Embedded returns how many texts were embedded so far, all purposes.
func (e *Embedder) Embedded() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	n := 0
	for _, c := range e.calls {
		n += len(c.Texts)
	}
	return n
}

// Vector is the fake vector of text in dims dimensions: a normalised bag
// of hashed words. A text with no word is the zero vector.
func Vector(text string, dims int) []float32 {
	v := make([]float32, dims)
	for _, w := range Words(text) {
		h := fnv.New32a()
		_, _ = h.Write([]byte(w))
		v[int(h.Sum32()%uint32(dims))]++ //nolint:gosec // dims is a positive vector size
	}
	var sum float64
	for _, x := range v {
		sum += float64(x) * float64(x)
	}
	if sum == 0 {
		return v
	}
	n := float32(math.Sqrt(sum))
	for i := range v {
		v[i] /= n
	}
	return v
}

// Words splits text into lowercase words without accents.
func Words(text string) []string {
	var b strings.Builder
	for _, r := range norm.NFD.String(text) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return strings.FieldsFunc(b.String(), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// Cosine is the cosine similarity of two vectors of the same length; 0
// when one of them is the zero vector.
func Cosine(a, b []float32) float64 {
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / math.Sqrt(na*nb)
}

var _ ports.Embedder = (*Embedder)(nil)
