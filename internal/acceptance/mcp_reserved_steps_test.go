package acceptance_test

import (
	"context"
	"fmt"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Steps of the reserved ids (F16-2, ADR 0099 "Built-in module ids are
// reserved", audit K-13): the user saves a local MCP server through the
// settings service; an id a built-in module owns, on or off, is refused with
// a code before anything is written.
func initMCPReservedIDs(sc *godog.ScenarioContext, world func() *mcpWorld) {
	step(sc, `^the user saves the local server "([^"]+)" running "([^"]+)"$`, func(id, program string) error {
		current := world()
		if err := current.settings(nil); err != nil {
			return err
		}
		current.refusal = current.service.Add(context.Background(), wails.MCPServerDraft{
			ID: id, Transport: ports.MCPStdio, Command: program, Enabled: true,
		})
		return nil
	})
	step(sc, `^the server is refused with "([^"]+)" for the id "([^"]+)"$`, func(code, id string) error {
		refusal := world().refusal
		coded, ok := errcode.As(refusal)
		if !ok || string(coded.Code) != code || coded.Params["id"] != id {
			return fmt.Errorf("refusal %w, want %s for the id %s", refusal, code, id)
		}
		return nil
	})
	step(sc, `^the settings hold no server "([^"]+)"$`, func(id string) error {
		for _, server := range world().store.Current().MCPServers {
			if server.ID == id {
				return fmt.Errorf("the settings hold the server %s: %+v", id, server)
			}
		}
		return nil
	})
}
