# language: en
@E9-2
Feature: Web search module
  The web search module gives the model the tool "websearch.search": a
  query goes to the search provider (Tavily) and the model gets back a
  numbered list of results, each with its title, its source and its
  snippet. Search results are external content: once the model has read
  them, the conversation is tainted for good and no side effect runs any
  more without the user's confirmation, for this conversation only.

  The module is off until the user enables it in Settings › Modules › Web
  search, where the API key is kept in the keychain. Enabling or disabling
  it applies on the next message, without restarting Kleia. Tavily's
  responses are replayed from testdata/: no scenario uses the network or a
  real key.

  Background:
    Given the permission of "websearch.search" is "auto" in the settings
    And the provider replays the response "search_ok.cassette"

  Scenario: the model receives the title, source and snippet of every result
    Given the user enabled the web search module in the settings with the API key "tvly-module-key"
    And the model searches the web for "hexagonal architecture" then answers "Here is what I found."
    When the user asks Kleia "What is hexagonal architecture?"
    Then the model receives these search results, numbered in order:
      | title                             | source                                                           | snippet                                                                                                            |
      | Hexagonal architecture (software) | https://en.wikipedia.org/wiki/Hexagonal_architecture_(software) | The hexagonal architecture, or ports and adapters architecture, is an architectural pattern used in software design. |
      | Ports & Adapters Architecture     | https://alistair.cockburn.us/hexagonal-architecture/            | Allow an application to equally be driven by users, programs, automated test or batch scripts.                     |
      | Hexagonal Architecture in Go      | https://example.org/go-hexagonal                                 | A practical guide to ports and adapters with Go interfaces.                                                        |
    And the provider received the query "hexagonal architecture" for 5 results

  Scenario: search results taint the conversation, so the next search asks for confirmation
    Given the user enabled the web search module in the settings with the API key "tvly-module-key"
    And the model searches the web for "hexagonal architecture", then for "ports and adapters", then answers "Done."
    When the user asks Kleia "Compare these two topics"
    Then the conversation is tainted
    And the first search ran without asking the user
    And the second search asked the user because the conversation is tainted, offering the scopes "once", "conversation" and "defaults"
    And the provider received exactly 2 requests

  Scenario: without an API key the model is told the search is not configured
    Given the user enabled the web search module in the settings without an API key
    And the model searches the web for "hexagonal architecture" then answers "I could not search."
    When the user asks Kleia "What is hexagonal architecture?"
    Then the model is told the search failed with "web search is not configured: the user must add the API key in Settings > Modules and plugins > Web search"
    And the interface shows the search as failed with the error code "tool.failed"
    And the conversation is tainted
    And no request reached the provider

  Scenario: the tool of a module the user never enabled is not offered to the model
    Given the user never enabled the web search module
    And the model only replies "I cannot search the web."
    When the user asks Kleia "What is hexagonal architecture?"
    Then the model was not offered the tool "websearch.search"
    And no request reached the provider

  Scenario: enabling the module in the settings offers its tool on the next message, without restart
    Given the user never enabled the web search module
    And the user already exchanged a message with Kleia
    When the user enables the web search module in the settings with the API key "tvly-settings-key"
    Then the model is offered the tool "websearch.search" on the user's next message

  Scenario: the API key saved in the module settings is the one sent to the provider
    Given the user enabled the web search module in the settings with the API key "tvly-settings-key"
    And the model searches the web for "hexagonal architecture" then answers "Here is what I found."
    When the user asks Kleia "What is hexagonal architecture?"
    Then the provider received the key "tvly-settings-key" as a bearer token, never in the request body
    And the settings list the module "websearch" as enabled, its secret field "api_key" kept in the keychain under "module/websearch/api_key"
