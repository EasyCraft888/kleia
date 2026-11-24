# language: en
@E9-6
Feature: SearXNG web search provider
  Besides Tavily, the user can choose SearXNG, the open-source metasearch
  engine they host themselves: web search then needs no API key and no
  account. The provider and the address of the instance are set in
  Settings › Modules › Web search; they are read on every search, so a
  change applies from the next one without restarting Kleia. SearXNG's
  responses are replayed from testdata/: no scenario uses the network.

  Background:
    Given the permission of "websearch.search" is "auto" in the settings
    And the SearXNG instance replays the response "search_ok.cassette"

  Scenario: with SearXNG chosen, the model receives the instance's results, at most 5 by default
    Given the user enabled the web search module in the settings with SearXNG at "http://localhost:8080"
    And the model searches the web for "hexagonal architecture" then answers "Here is what I found."
    When the user asks Kleia "What is hexagonal architecture?"
    Then the model receives these search results, numbered in order:
      | title                             | source                                                           | snippet                                                                                                            |
      | Hexagonal architecture (software) | https://en.wikipedia.org/wiki/Hexagonal_architecture_(software) | The hexagonal architecture, or ports and adapters architecture, is an architectural pattern used in software design. |
      | Ports & Adapters Architecture     | https://alistair.cockburn.us/hexagonal-architecture/            | Allow an application to equally be driven by users, programs, automated test or batch scripts.                     |
      | Hexagonal Architecture in Go      | https://example.org/go-hexagonal                                 | A practical guide to ports and adapters with Go interfaces.                                                        |
      | Testing a hexagonal application   | https://example.org/hexagonal-testing                            | Drive the core through its ports with test doubles.                                                                |
      | Hexagonal versus layered          | https://example.org/hexagonal-vs-layered                         | How ports and adapters differ from a layered architecture.                                                         |
    And the SearXNG instance at "localhost:8080" received the query "hexagonal architecture" in JSON format, with no API key

  Scenario: without an address the model is told to set it, and nothing is sent
    Given the user enabled the web search module in the settings with SearXNG and no address
    And the model searches the web for "hexagonal architecture" then answers "I could not search."
    When the user asks Kleia "What is hexagonal architecture?"
    Then the model is told the search failed with "web search is not configured: the user must set the SearXNG address in Settings > Modules and plugins > Web search"
    And no request reached the provider

  Scenario: an instance with its JSON output disabled gives the model the fix, not a key error
    Given the SearXNG instance replays the response "json_disabled.cassette"
    And the user enabled the web search module in the settings with SearXNG at "http://localhost:8080"
    And the model searches the web for "hexagonal architecture" then answers "I could not search."
    When the user asks Kleia "What is hexagonal architecture?"
    Then the model is told the search failed with "the SearXNG instance refused the request: its JSON output must be enabled (add json to search.formats in its settings.yml)"

  Scenario Outline: a failure of the instance becomes a provider-independent message
    Given the SearXNG instance replays the response "<response>"
    And the user enabled the web search module in the settings with SearXNG at "http://localhost:8080"
    And the model searches the web for "hexagonal architecture" then answers "I could not search."
    When the user asks Kleia "What is hexagonal architecture?"
    Then the model is told the search failed with "<message>"

    Examples:
      | response              | message                      |
      | rate_limited.cassette | rate limited, try later      |
      | server_error.cassette | web search is unavailable    |

  Scenario: switching from Tavily to SearXNG applies from the next search, without restart
    Given the user enabled the web search module in the settings with the API key "tvly-module-key"
    And the user already exchanged a message with Kleia
    When the user switches the web search provider to SearXNG at "http://127.0.0.1:8888"
    And the model searches the web for "hexagonal architecture" then answers "Here is what I found."
    And the user asks Kleia "What is hexagonal architecture?"
    Then the SearXNG instance at "127.0.0.1:8888" received the query "hexagonal architecture" in JSON format, with no API key

  Scenario: the settings save the provider and the address, and refuse an address that is not a URL
    Given the user enabled the web search module in the settings with SearXNG at "http://localhost:8080"
    Then the settings hold the web search provider "searxng" at "http://localhost:8080"
    When the user saves the web search module with SearXNG at "not a url"
    Then the settings refuse the field "searxng_url"
