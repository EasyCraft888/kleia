package yamlconfig

import (
	"encoding/json"
	"fmt"
	"sort"

	"go.yaml.in/yaml/v3"

	"github.com/easycraft/kleia/internal/ports"
)

// Marshal writes a configuration in the file format.
func Marshal(s ports.Settings) ([]byte, error) {
	f := file{Version: Version, DefaultModel: s.DefaultModel, AllowedFolders: s.AllowedFolders, Language: s.Language, ExplainCommands: s.ExplainCommands, TrustedPluginKeys: s.TrustedPluginKeys}
	for _, p := range s.Providers {
		f.Providers = append(f.Providers, providerFile{
			ID: p.ID, Kind: p.Kind, BaseURL: p.BaseURL, APIKey: string(p.APIKey), Models: p.Models, Local: p.Local,
			Trusted: p.Trusted, NativeAttachments: nativeAttachmentsToFile(p.NativeAttachments),
		})
	}
	for _, r := range s.Permissions {
		f.Permissions = append(f.Permissions, permissionFile{Pattern: r.Pattern, Level: string(r.Level), Constraints: constraintsToFile(r.Constraints)})
	}
	f.ContaminatedGrants = contaminatedGrantsToFile(s.ContaminatedGrants)
	if len(s.Modules) > 0 {
		f.Modules = map[string]moduleFile{}
		for _, id := range sortedKeys(s.Modules) {
			m := s.Modules[id]
			cfg, err := fromJSON(m.Config)
			if err != nil {
				return nil, fmt.Errorf("yamlconfig: modules.%s: %w", id, err)
			}
			enabled := m.Enabled
			mf := moduleFile{Enabled: &enabled, Config: cfg}
			for _, accID := range sortedKeys(m.Accounts) {
				a := m.Accounts[accID]
				accCfg, err := fromJSON(a.Config)
				if err != nil {
					return nil, fmt.Errorf("yamlconfig: modules.%s.accounts.%s: %w", id, accID, err)
				}
				if mf.Accounts == nil {
					mf.Accounts = map[string]accountFile{}
				}
				mf.Accounts[accID] = accountFile{Kind: a.Kind, Stamp: a.Stamp, Config: accCfg}
			}
			f.Modules[id] = mf
		}
	}
	if len(s.Plugins) > 0 {
		f.Plugins = map[string]pluginFile{}
		for _, id := range sortedKeys(s.Plugins) {
			p := s.Plugins[id]
			cfg, err := fromJSON(p.Config)
			if err != nil {
				return nil, fmt.Errorf("yamlconfig: plugins.%s: %w", id, err)
			}
			f.Plugins[id] = pluginFile{Enabled: p.Enabled, Config: cfg, Capabilities: p.Capabilities, AcceptedKey: p.AcceptedKey}
		}
	}
	native := s.Notifications.Native
	f.Notifications = &notificationsFile{Native: &native, Sources: s.Notifications.Sources}
	if b := s.Budget; b != nil {
		f.Budget = &budgetFile{MonthlyLimit: b.MonthlyLimit, Currency: b.Currency}
	}
	for _, p := range s.Pricing {
		f.Pricing = append(f.Pricing, priceFile{
			Provider: p.Provider, Model: p.Model, Input: p.InputPerM, Output: p.OutputPerM,
			CacheRead: p.CacheReadPerM, CacheWrite: p.CacheWritePerM,
		})
	}
	f.MCP = mcpToFile(s.MCPServers)
	f.Attachments = attachmentsToFile(s.Attachments)
	f.Knowledge = knowledgeToFile(s.Knowledge)
	f.Documents = documentsToFile(s.Documents)
	f.Transcription = transcriptionToFile(s.Transcription)
	f.Toolkit = toolkitToFile(s.Toolkit)
	f.Setup = setupToFile(s.Setup)
	f.Incognito = incognitoToFile(s.Incognito)
	f.Contamination = contaminationToFile(s.Contamination)
	f.SubAgents = subAgentsToFile(s.SubAgents)
	data, err := yaml.Marshal(f)
	if err != nil {
		return nil, fmt.Errorf("yamlconfig: %w", err)
	}
	return data, nil
}

func fromJSON(raw json.RawMessage) (map[string]any, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("unreadable configuration: %w", err)
	}
	return m, nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
