# language: en
@E9-8
Feature: Brave Search web search provider
  Brave Search is the default web search provider of a new setup: it
  searches Brave's own index, with one API key (a free plan exists) and
  nothing to run beside Kleia. Tavily and SearXNG stay available. A setup
  saved when Tavily was the only provider keeps searching with Tavily. The
  key is kept in the keychain and sent in a header, never in the address.
  Brave's responses are replayed from testdata/: no scenario uses the
  network or a real key.

  Background:
    Given the permission of "websearch.search" is "auto" in the settings
    And the Brave Search API replays the response "search_ok.cassette"

  Scenario: a new setup of the web search module offers Brave Search
    Given the user never enabled the web search module
    Then the settings page of the web search module offers the provider "brave"

  Scenario: with Brave Search, the model receives the results as plain text
    Given the user enabled the web search module in the settings with Brave Search and the API key "BSA-module-key"
    And the model searches the web for "hexagonal architecture" then answers "Here is what I found."
    When the user asks Kleia "What is hexagonal architecture?"
    Then the model receives these search results, numbered in order:
      | title                                         | source                                                           | snippet                                                                                                            |
      | Hexagonal architecture (software) - Wikipedia | https://en.wikipedia.org/wiki/Hexagonal_architecture_(software) | The hexagonal architecture, or ports and adapters architecture, is an architectural pattern used in software design. |
      | Ports & Adapters Architecture                 | https://alistair.cockburn.us/hexagonal-architecture/            | Allow an application to equally be driven by users, programs, automated test or batch scripts.                     |
      | Hexagonal Architecture in Go                  | https://example.org/go-hexagonal                                 | A practical guide to ports and adapters with Go interfaces <not a tag>.                                            |
    And Brave Search received the query "hexagonal architecture" for 5 results, with the key "BSA-module-key" in a header and not in the address
    And the settings list the module "websearch" as enabled, its secret field "brave_api_key" kept in the keychain under "module/websearch/brave_api_key"

  Scenario: without a Brave Search key the model is told to add it, and nothing is sent
    Given the user enabled the web search module in the settings with Brave Search and no API key
    And the model searches the web for "hexagonal architecture" then answers "I could not search."
    When the user asks Kleia "What is hexagonal architecture?"
    Then the model is told the search failed with "web search is not configured: the user must add the Brave Search API key in Settings > Modules and plugins > Web search"
    And no request reached the provider

  Scenario Outline: a Brave Search error becomes a provider-independent message
    Given the Brave Search API replays the response "<response>"
    And the user enabled the web search module in the settings with Brave Search and the API key "BSA-module-key"
    And the model searches the web for "hexagonal architecture" then answers "I could not search."
    When the user asks Kleia "What is hexagonal architecture?"
    Then the model is told the search failed with "<message>"

    Examples:
      | response              | message                   |
      | unauthorized.cassette | the API key was rejected  |
      | rate_limited.cassette | rate limited, try later   |
      | server_error.cassette | web search is unavailable |

  Scenario: a setup saved when Tavily was the only provider keeps searching with Tavily
    Given the provider replays the response "search_ok.cassette"
    And the user enabled the web search module in the settings with the API key "tvly-legacy-key"
    And the model searches the web for "hexagonal architecture" then answers "Here is what I found."
    When the user asks Kleia "What is hexagonal architecture?"
    Then the provider received the key "tvly-legacy-key" as a bearer token, never in the request body
