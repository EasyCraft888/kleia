# language: en
Feature: Wasm plugin host functions
  Plugin tools and the module tools a plugin calls both go through Command.
  The guest speaks JSON-RPC 2.0 through kleia.mcp. The host stores the plugin
  id at instantiation and ignores any caller id inside the message.

  @E11-2
  Scenario: a forbidden plugin tool is journaled and the guest is not entered
    Given a wasm plugin "weather" exporting the tool "forecast"
    And the tool "local.weather.forecast" is forbidden
    When the model calls "local.weather.forecast"
    Then the journal records "local.weather.forecast" as "forbidden" and "not_run"
    And the guest was not entered

  @E11-2
  Scenario: an allowed plugin tool returns the guest text
    Given a wasm plugin "weather" exporting the tool "forecast"
    And the tool "local.weather.forecast" is allowed
    When the model calls "local.weather.forecast"
    Then the plugin returns "sunny"

  @E11-2
  Scenario: a guest call to an accepted module tool runs that command with the plugin id
    Given a wasm plugin "weather" that calls the module tool "files.read"
    And the tool "local.weather.forecast" is allowed
    And a module tool "files.read" is registered
    When the model calls "local.weather.forecast" as the agent "assistant"
    Then the command "files.read" ran
    And the call chain of "files.read" ends with the plugin "weather"
    And the call chain of "files.read" keeps the agent "assistant"
    And the call chain of "files.read" does not name "other"

  @E11-2
  Scenario: a guest call to a module tool outside the accepted list runs no command
    Given a wasm plugin "weather" that calls the module tool "files.write" and may call "files.read"
    And the tool "local.weather.forecast" is allowed
    And a module tool "files.write" is registered
    When the model calls "local.weather.forecast"
    Then the command "files.write" did not run
    And the plugin returns "sunny"

  @E11-2
  Scenario: importing kleia.mcp without the modules capability fails to instantiate
    Given a wasm plugin "weather" that imports kleia.mcp without the capability "modules"
    When the plugin is started
    Then the plugin fails to instantiate with an unresolved import
