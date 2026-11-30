package yamlconfig

import (
	"encoding/json"
	"fmt"
	"sort"

	"go.yaml.in/yaml/v3"

	"github.com/easycraft/kleia/internal/ports"
)

// Marshal writes a configuration in the file format.
func Marshal(settings ports.Settings) ([]byte, error) {
	out := file{Version: Version, DefaultModel: settings.DefaultModel, AllowedFolders: settings.AllowedFolders, Language: settings.Language, ExplainCommands: settings.ExplainCommands, TrustedPluginKeys: settings.TrustedPluginKeys}
	for _, provider := range settings.Providers {
		out.Providers = append(out.Providers, providerFile{
			ID: provider.ID, Kind: provider.Kind, BaseURL: provider.BaseURL, APIKey: string(provider.APIKey), Models: provider.Models, Local: provider.Local,
			Trusted: provider.Trusted, NativeAttachments: nativeAttachmentsToFile(provider.NativeAttachments),
		})
	}
	for _, rule := range settings.Permissions {
		out.Permissions = append(out.Permissions, permissionFile{Pattern: rule.Pattern, Level: string(rule.Level), Constraints: constraintsToFile(rule.Constraints)})
	}
	out.ContaminatedGrants = contaminatedGrantsToFile(settings.ContaminatedGrants)
	if len(settings.Modules) > 0 {
		out.Modules = map[string]moduleFile{}
		for _, id := range sortedKeys(settings.Modules) {
			moduleConfig := settings.Modules[id]
			config, err := fromJSON(moduleConfig.Config)
			if err != nil {
				return nil, fmt.Errorf("yamlconfig: modules.%s: %w", id, err)
			}
			enabled := moduleConfig.Enabled
			module := moduleFile{Enabled: &enabled, Config: config}
			for _, accountID := range sortedKeys(moduleConfig.Accounts) {
				account := moduleConfig.Accounts[accountID]
				accountConfig, err := fromJSON(account.Config)
				if err != nil {
					return nil, fmt.Errorf("yamlconfig: modules.%s.accounts.%s: %w", id, accountID, err)
				}
				if module.Accounts == nil {
					module.Accounts = map[string]accountFile{}
				}
				module.Accounts[accountID] = accountFile{Kind: account.Kind, Stamp: account.Stamp, Config: accountConfig}
			}
			out.Modules[id] = module
		}
	}
	if len(settings.Plugins) > 0 {
		out.Plugins = map[string]pluginFile{}
		for _, id := range sortedKeys(settings.Plugins) {
			plugin := settings.Plugins[id]
			config, err := fromJSON(plugin.Config)
			if err != nil {
				return nil, fmt.Errorf("yamlconfig: plugins.%s: %w", id, err)
			}
			out.Plugins[id] = pluginFile{Enabled: plugin.Enabled, Config: config, Capabilities: plugin.Capabilities, AcceptedKey: plugin.AcceptedKey}
		}
	}
	native := settings.Notifications.Native
	out.Notifications = &notificationsFile{Native: &native, Sources: settings.Notifications.Sources}
	if budget := settings.Budget; budget != nil {
		out.Budget = &budgetFile{MonthlyLimit: budget.MonthlyLimit, Currency: budget.Currency}
	}
	for _, price := range settings.Pricing {
		out.Pricing = append(out.Pricing, priceFile{
			Provider: price.Provider, Model: price.Model, Input: price.InputPerM, Output: price.OutputPerM,
			CacheRead: price.CacheReadPerM, CacheWrite: price.CacheWritePerM,
		})
	}
	out.MCP = mcpToFile(settings.MCPServers)
	out.Attachments = attachmentsToFile(settings.Attachments)
	out.Knowledge = knowledgeToFile(settings.Knowledge)
	out.Documents = documentsToFile(settings.Documents)
	out.Transcription = transcriptionToFile(settings.Transcription)
	out.Toolkit = toolkitToFile(settings.Toolkit)
	out.Setup = setupToFile(settings.Setup)
	out.Incognito = incognitoToFile(settings.Incognito)
	out.Contamination = contaminationToFile(settings.Contamination)
	out.SubAgents = subAgentsToFile(settings.SubAgents)
	data, err := yaml.Marshal(out)
	if err != nil {
		return nil, fmt.Errorf("yamlconfig: %w", err)
	}
	return data, nil
}

func fromJSON(raw json.RawMessage) (map[string]any, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, fmt.Errorf("unreadable configuration: %w", err)
	}
	return fields, nil
}

func sortedKeys[V any](entries map[string]V) []string {
	keys := make([]string, 0, len(entries))
	for key := range entries {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
