# language: en
@E9-3
Feature: Web search results for the interface
  Besides the numbered text the model reads, a web search gives the
  interface its results as structured data: the title, the link and the
  snippet of each result, so the chat can show them as cards. That data
  travels with the tool call: in the event the interface receives when the
  search finishes, and in the conversation saved on disk, so reopening it
  shows the same results. It is never sent to the model.

  Only web links (http or https, with a host) are kept: a result whose link
  is anything else reaches neither the model nor the interface. Tavily's
  responses are replayed from testdata/: no scenario uses the network or a
  real key.

  Background:
    Given the permission of "websearch.search" is "auto" in the settings
    And the user enabled the web search module in the settings with the API key "tvly-module-key"
    And the model searches the web for "hexagonal architecture" then answers "Here is what I found."

  Scenario: the interface receives the title, link and snippet of every result when the search finishes
    Given the provider replays the response "search_ok.cassette"
    When the user asks Kleia "What is hexagonal architecture?"
    Then the interface shows the finished search with these results, in order:
      | title                             | url                                                              | snippet                                                                                                            |
      | Hexagonal architecture (software) | https://en.wikipedia.org/wiki/Hexagonal_architecture_(software) | The hexagonal architecture, or ports and adapters architecture, is an architectural pattern used in software design. |
      | Ports & Adapters Architecture     | https://alistair.cockburn.us/hexagonal-architecture/            | Allow an application to equally be driven by users, programs, automated test or batch scripts.                     |
      | Hexagonal Architecture in Go      | https://example.org/go-hexagonal                                 | A practical guide to ports and adapters with Go interfaces.                                                        |

  Scenario: reopening the conversation after a restart shows the same results
    Given the provider replays the response "search_ok.cassette"
    And the user asked Kleia "What is hexagonal architecture?" in a conversation saved on disk
    When the user reopens the conversation after restarting Kleia
    Then the reopened conversation shows the search with these results, in order:
      | title                             | url                                                              | snippet                                                                                                            |
      | Hexagonal architecture (software) | https://en.wikipedia.org/wiki/Hexagonal_architecture_(software) | The hexagonal architecture, or ports and adapters architecture, is an architectural pattern used in software design. |
      | Ports & Adapters Architecture     | https://alistair.cockburn.us/hexagonal-architecture/            | Allow an application to equally be driven by users, programs, automated test or batch scripts.                     |
      | Hexagonal Architecture in Go      | https://example.org/go-hexagonal                                 | A practical guide to ports and adapters with Go interfaces.                                                        |

  Scenario: a result whose link is not a web link reaches neither the model nor the interface
    Given the provider replays the response "search_unsafe_link.cassette"
    When the user asks Kleia "What is hexagonal architecture?"
    Then the model receives these search results, numbered in order:
      | title                             | source                                                           | snippet                                                                                                            |
      | Hexagonal architecture (software) | https://en.wikipedia.org/wiki/Hexagonal_architecture_(software) | The hexagonal architecture, or ports and adapters architecture, is an architectural pattern used in software design. |
      | Hexagonal Architecture in Go      | https://example.org/go-hexagonal                                 | A practical guide to ports and adapters with Go interfaces.                                                        |
    And nothing the model received mentions "javascript:" or "Free architecture course"
    And the interface shows the finished search with these results, in order:
      | title                             | url                                                              | snippet                                                                                                            |
      | Hexagonal architecture (software) | https://en.wikipedia.org/wiki/Hexagonal_architecture_(software) | The hexagonal architecture, or ports and adapters architecture, is an architectural pattern used in software design. |
      | Hexagonal Architecture in Go      | https://example.org/go-hexagonal                                 | A practical guide to ports and adapters with Go interfaces.                                                        |
