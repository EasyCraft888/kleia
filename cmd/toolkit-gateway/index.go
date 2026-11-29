package main

import (
	"context"
	"fmt"
	"sync"

	"github.com/easycraft/kleia/internal/adapters/qdrant"
	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/ports"
)

// qdrantKeyRef names the gateway's Qdrant key, read from its environment.
const qdrantKeyRef = ports.SecretRef("provider/" + ports.KnowledgeStoreQdrant)

// indexes opens the semantic index of each collection the gateway serves
// (ADR 0084 § Index), on Qdrant over gRPC (ADR 0083). Each index owns its
// connection; close closes them all, once the server has stopped.
type indexes struct {
	url, key string

	mu     sync.Mutex
	opened []*qdrant.Index
}

// indexUpstream is the Index upstream of cfg, nil when no Qdrant is
// configured. An address the adapter refuses stops the gateway.
func indexUpstream(cfg gateway.Config) (*indexes, error) {
	if cfg.QdrantURL == "" {
		return nil, nil //nolint:nilnil // no upstream is no error
	}
	if err := qdrant.CheckAddress(cfg.QdrantURL); err != nil {
		return nil, fmt.Errorf("KLEIA_TOOLKIT_QDRANT_URL: %w", err)
	}
	return &indexes{url: cfg.QdrantURL, key: cfg.QdrantAPIKey}, nil
}

// open opens the index of collection; it sends no request.
func (x *indexes) open(collection string) (gateway.Index, error) {
	o := qdrant.Options{URL: x.url, Collection: collection}
	if x.key != "" {
		o.APIKey, o.Secrets = qdrantKeyRef, envSecret(x.key)
	}
	idx, err := qdrant.New(o)
	if err != nil {
		return nil, fmt.Errorf("qdrant: %w", err)
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	x.opened = append(x.opened, idx)
	return idx, nil
}

// close closes every index opened.
func (x *indexes) close() {
	if x == nil {
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	for _, idx := range x.opened {
		_ = idx.Close()
	}
	x.opened = nil
}

// envSecret is the Qdrant key of the gateway's environment, as the
// adapter reads a key.
type envSecret string

func (s envSecret) Get(context.Context, ports.SecretRef) (string, error) { return string(s), nil }
