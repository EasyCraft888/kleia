# language: en
Feature: Plugin exports to its dependents
  A plugin exports some of its tools to other plugins in plugin.yaml:
  "plugins" (other plugins only) or "both" (plugins and the model); an
  unlisted tool is for the model only. A plugin calls, through kleia.mcp,
  only the tools exported by the plugins it depends on. The call goes
  through the security core on the target tool's own rule, with the chain
  [agent, plugin]: a rule that asks the user still asks, and a refused or
  impossible call never reaches the dependency's guest.

  Background:
    Given the plugin "contacts" lists the tools "lookup" and "purge" and exports "lookup" to "plugins"
    And the rule for "local.planner.plan" is "auto"

  @E13-25
  Scenario: a tool exported to plugins only is not offered to the model, and the model calling it gets unknown_tool
    Given the rule for "local.contacts.lookup" is "auto"
    And only the plugin "contacts" is running
    When the model of the agent "assistant" calls "local.contacts.lookup"
    Then the model gets the status "unknown_tool"
    And the model's tool list leaves out "local.contacts.lookup"
    And the model's tool list includes "local.contacts.purge"
    And the guest of "contacts" never received tools/call

  @E13-25
  Scenario: a plugin calls the tool its dependency exports, with the chain agent then plugin
    Given the plugin "planner" depends on "contacts" and its tool "plan" calls "local.contacts.lookup"
    And the rule for "local.contacts.lookup" is "auto"
    And the plugins "contacts" and "planner" are running
    When the model of the agent "assistant" calls "local.planner.plan"
    Then the guest of "planner" received the text "found" from "local.contacts.lookup"
    And the journaled chain of "local.contacts.lookup" is the agent "assistant" then the plugin "planner"

  @E13-25
  Scenario: a plugin calling a tool its dependency does not export, or another plugin's export, gets invalid params
    Given the plugin "weather" lists the tool "forecast" and exports it to "plugins"
    And the plugin "planner" depends on "contacts" and its tool "plan" calls "local.contacts.purge" then "local.weather.forecast"
    And the rule for "local.contacts.purge" is "auto"
    And the rule for "local.weather.forecast" is "auto"
    And the plugins "contacts", "weather" and "planner" are running
    When the model of the agent "assistant" calls "local.planner.plan"
    Then the guest of "planner" received the JSON-RPC error -32602 from "local.contacts.purge"
    And the guest of "planner" received the JSON-RPC error -32602 from "local.weather.forecast"
    And the guest of "contacts" never received tools/call
    And the guest of "weather" never received tools/call

  @E13-25
  Scenario: an export with a confirm rule still asks the user when an auto plugin tool triggers it, and a refusal never reaches the dependency
    Given the plugin "planner" depends on "contacts" and its tool "plan" calls "local.contacts.lookup"
    And the rule for "local.contacts.lookup" is "confirm"
    And the user refuses every approval
    And the plugins "contacts" and "planner" are running
    When the model of the agent "assistant" calls "local.planner.plan"
    Then the user was asked to approve "local.contacts.lookup" for the agent "assistant" then the plugin "planner"
    And the user was not asked to approve "local.planner.plan"
    And the guest of "contacts" never received tools/call
    And the guest of "planner" received a JSON-RPC error from "local.contacts.lookup"

  @E13-25
  Scenario: when its dependency is stopped, a plugin gets a JSON-RPC error and the dependency is not called
    Given the plugin "planner" depends on "contacts" and its tool "plan" calls "local.contacts.lookup"
    And the rule for "local.contacts.lookup" is "auto"
    And the plugins "contacts" and "planner" are running
    And the plugin "contacts" has been stopped
    When the model of the agent "assistant" calls "local.planner.plan"
    Then the guest of "planner" received the JSON-RPC error -32000 from "local.contacts.lookup"
    And the guest of "contacts" never received tools/call
    And the journal has no entry for "local.contacts.lookup"
