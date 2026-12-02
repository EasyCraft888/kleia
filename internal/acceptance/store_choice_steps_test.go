package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/cucumber/godog"
	"go.yaml.in/yaml/v3"
)

// Vector store choice steps: the consent to the semantic index's store, as
// the knowledge.store section of config.yaml records it, read as the user
// reads it. The store is chosen on the Wails KnowledgeService of the
// semantic search settings steps (its Background builds the service), by
// the toolkit index steps (E45-5).

// fileStore is the knowledge.store section of the configuration file, as
// the user reads it; nil when absent. The file must load.
func fileStore(ctx context.Context) (map[string]any, error) {
	if _, err := knowledgeReload(ctx); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(ksv.dir, "config.yaml"))
	if err != nil {
		return nil, fmt.Errorf("reading the file: %w", err)
	}
	var doc struct {
		Knowledge struct {
			Store map[string]any `yaml:"store"`
		} `yaml:"knowledge"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("the file is not YAML: %w", err)
	}
	return doc.Knowledge.Store, nil
}

func initStoreChoice(sc *godog.ScenarioContext) {
	consent := func(ctx context.Context) (string, error) {
		store, err := fileStore(ctx)
		if err != nil {
			return "", err
		}
		if store == nil {
			return "", errors.New("the file has no knowledge.store section")
		}
		switch at := store["consented_at"].(type) {
		case nil:
			return "", nil
		case string:
			return at, nil
		case time.Time:
			return at.UTC().Format(time.RFC3339), nil
		default:
			return "", fmt.Errorf("knowledge.store.consented_at is %v", at)
		}
	}
	step(sc, `^the configuration file records the consent to the store on "([^"]+)"$`, func(ctx context.Context, at string) error {
		want, err := time.Parse(time.RFC3339, at)
		if err != nil {
			return fmt.Errorf("date: %w", err)
		}
		got, err := consent(ctx)
		if err != nil {
			return err
		}
		t, err := time.Parse(time.RFC3339, got)
		if err != nil || !t.Equal(want) {
			return fmt.Errorf("knowledge.store.consented_at is %q, want %s", got, at)
		}
		return nil
	})
	step(sc, `^the configuration file records no consent to the store$`, func(ctx context.Context) error {
		got, err := consent(ctx)
		if err != nil {
			return err
		}
		if got != "" {
			return fmt.Errorf("knowledge.store.consented_at is %q, want none", got)
		}
		return nil
	})
}
