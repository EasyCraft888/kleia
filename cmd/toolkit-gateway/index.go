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

// indexUpstream is the Index upstream of config, nil when no Qdrant is
// configured. An address the adapter refuses stops the gateway.
func indexUpstream(config gateway.Config) (*indexes, error) {
	if config.QdrantURL == "" {
		return nil, nil //nolint:nilnil // no upstream is no error
	}
	if err := qdrant.CheckAddress(config.QdrantURL); err != nil {
		return nil, fmt.Errorf("KLEIA_TOOLKIT_QDRANT_URL: %w", err)
	}
	return &indexes{url: config.QdrantURL, key: config.QdrantAPIKey}, nil
}

// open opens the index of collection; it sends no request.
func (indexes *indexes) open(collection string) (gateway.Index, error) {
	options := qdrant.Options{URL: indexes.url, Collection: collection}
	if indexes.key != "" {
		options.APIKey, options.Secrets = qdrantKeyRef, environmentSecret(indexes.key)
	}
	index, err := qdrant.New(options)
	if err != nil {
		return nil, fmt.Errorf("qdrant: %w", err)
	}
	indexes.mu.Lock()
	defer indexes.mu.Unlock()
	indexes.opened = append(indexes.opened, index)
	return index, nil
}

// close closes every index opened.
func (indexes *indexes) close() {
	if indexes == nil {
		return
	}
	indexes.mu.Lock()
	defer indexes.mu.Unlock()
	for _, index := range indexes.opened {
		_ = index.Close()
	}
	indexes.opened = nil
}

// environmentSecret is the Qdrant key of the gateway's environment, as the
// adapter reads a key.
type environmentSecret string

func (secret environmentSecret) Get(context.Context, ports.SecretRef) (string, error) {
	return string(secret), nil
}
