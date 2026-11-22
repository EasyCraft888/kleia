# language: en
@E9-1
Feature: Web search provider
  Kleia searches the web through a provider-independent port: a query (text,
  maximum number of results) gives back neutral results (title, URL,
  snippet). The first adapter is Tavily. Its API key is read from the
  secrets vault on every search, never kept by the adapter. Tavily's
  responses are replayed from testdata/: no scenario uses the network or a
  real key.

  Background:
    Given the Tavily search provider configured with the secret "websearch/tavily"

  Scenario: results are mapped from the provider's response
    Given the vault holds the key "tvly-vault-key" for "websearch/tavily"
    And the provider replays the response "search_ok.cassette"
    When Kleia searches the web for "hexagonal architecture"
    Then the search returns the results
      | title                             | url                                                              | snippet                                                                                                            |
      | Hexagonal architecture (software) | https://en.wikipedia.org/wiki/Hexagonal_architecture_(software) | The hexagonal architecture, or ports and adapters architecture, is an architectural pattern used in software design. |
      | Ports & Adapters Architecture     | https://alistair.cockburn.us/hexagonal-architecture/            | Allow an application to equally be driven by users, programs, automated test or batch scripts.                     |
      | Hexagonal Architecture in Go      | https://example.org/go-hexagonal                                 | A practical guide to ports and adapters with Go interfaces.                                                        |
    And the provider received the query "hexagonal architecture" for 5 results
    And the provider received the key "tvly-vault-key" as a bearer token, never in the request body

  Scenario Outline: the number of results asked of the provider stays between 1 and 10
    Given the vault holds the key "tvly-vault-key" for "websearch/tavily"
    And the provider replays the response "search_ok.cassette"
    When Kleia searches the web for "hexagonal architecture" with at most <asked> results
    Then the provider received the query "hexagonal architecture" for <sent> results

    Examples:
      | asked | sent |
      | 0     | 5    |
      | -3    | 5    |
      | 7     | 7    |
      | 25    | 10   |

  Scenario: a missing key fails the search before anything is sent
    Given the vault holds no key for "websearch/tavily"
    And the provider replays the response "search_ok.cassette"
    When Kleia searches the web for "hexagonal architecture"
    Then the search fails because the secret is not found
    And no request reached the provider

  Scenario: a key stored after the provider was set up is used without rebuilding it
    Given the vault holds no key for "websearch/tavily"
    And the provider replays the response "search_ok.cassette"
    And a first search failed because the secret was not found
    And the key "tvly-late-key" is then stored in the vault for "websearch/tavily"
    When Kleia searches the web for "hexagonal architecture"
    Then the search returns 3 results
    And the provider received the key "tvly-late-key" as a bearer token, never in the request body

  Scenario: an empty query is refused without calling the provider
    Given the vault holds the key "tvly-vault-key" for "websearch/tavily"
    And the provider replays the response "search_ok.cassette"
    When Kleia searches the web for ""
    Then the search fails
    And no request reached the provider

  Scenario Outline: a provider error becomes a provider-independent failure
    Given the vault holds the key "tvly-vault-key" for "websearch/tavily"
    And the provider replays the response "<response>"
    When Kleia searches the web for "hexagonal architecture"
    Then the search fails as "<failure>"
    And the provider received exactly 1 request

    Examples:
      | response              | failure      |
      | unauthorized.cassette | unauthorized |
      | rate_limited.cassette | rate limited |
      | server_error.cassette | unavailable  |
