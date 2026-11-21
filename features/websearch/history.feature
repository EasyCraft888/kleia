# language: en
@E9-5
Feature: Web search history
  The "Web search" panel lists the searches Kleia ran on the web, across all
  conversations: the 50 most recent, newest first. Each entry gives the
  query, when its results came back, its conversation (id and title, so the
  panel can open it) and the results the chat shows for it. The history is
  read from the saved conversations: nothing else is stored, so there is
  nothing to keep in sync.

  Only the searches that succeeded are listed, including a search that
  found nothing. A search that failed or that the user refused is left out,
  and so are the calls of every other tool. A search saved before Kleia
  kept the time of each message has no time: it comes after the others.

  The history is a user action, not a tool call: it is listed while the
  module is off, and then says so, for the panel to point to the settings.

  Scenario: searches from two conversations are listed newest first, with their conversation
    Given the user enabled the web search module in the settings with the API key "tvly-module-key"
    And the conversation "trip-lyon" titled "Trip to Lyon" holds these web searches:
      | query             | results at           | results |
      | trains paris lyon | 2026-11-20T08:00:00Z | 3       |
      | hotels lyon       | 2026-11-21T09:00:00Z | 2       |
    And the conversation "hexagonal" titled "Hexagonal architecture" holds these web searches:
      | query                  | results at           | results |
      | hexagonal architecture | 2026-11-20T12:00:00Z | 3       |
    When the user opens the web search history
    Then the history lists exactly, in order:
      | conversation id | conversation title     | query                  | at                   | results |
      | trip-lyon       | Trip to Lyon           | hotels lyon            | 2026-11-21T09:00:00Z | 2       |
      | hexagonal       | Hexagonal architecture | hexagonal architecture | 2026-11-20T12:00:00Z | 3       |
      | trip-lyon       | Trip to Lyon           | trains paris lyon      | 2026-11-20T08:00:00Z | 3       |
    And each entry carries the results the chat shows for its search
    And the history says the web search module is on

  Scenario: only successful web searches are listed, a search that found nothing included
    Given the conversation "mixed" titled "Mixed bag" holds these tool calls:
      | tool             | query                  | at                   | outcome             |
      | websearch.search | hexagonal architecture | 2026-11-21T08:00:00Z | 3 results           |
      | websearch.search | paris weather          | 2026-11-21T08:10:00Z | failed              |
      | websearch.search | lyon hotels            | 2026-11-21T08:20:00Z | refused by the user |
      | memory.search    | claire                 | 2026-11-21T08:30:00Z | 1 result            |
      | websearch.search | zzqx unknown topic     | 2026-11-21T08:40:00Z | no results          |
    When the user opens the web search history
    Then the history lists exactly, in order:
      | conversation id | conversation title | query                  | at                   | results |
      | mixed           | Mixed bag          | zzqx unknown topic     | 2026-11-21T08:40:00Z | 0       |
      | mixed           | Mixed bag          | hexagonal architecture | 2026-11-21T08:00:00Z | 3       |

  Scenario: only the 50 most recent searches are listed
    Given the conversation "research" titled "Research" holds 51 web searches, the n-th for "topic n" at n minutes past "2026-11-01T08:00:00Z"
    When the user opens the web search history
    Then the history lists 50 searches, from "topic 51" down to "topic 2"

  Scenario: with the module off, the history is still listed and says the module is off
    Given the user never enabled the web search module
    And the conversation "trip-lyon" titled "Trip to Lyon" holds these web searches:
      | query       | results at           | results |
      | hotels lyon | 2026-11-21T09:00:00Z | 2       |
    When the user opens the web search history
    Then the history says the web search module is off
    And the history lists exactly, in order:
      | conversation id | conversation title | query       | at                   | results |
      | trip-lyon       | Trip to Lyon       | hotels lyon | 2026-11-21T09:00:00Z | 2       |

  Scenario: a search saved before message times were kept has no time and comes last
    Given the conversation "old-notes" titled "Old notes" holds these web searches:
      | query             | results at | results |
      | first old search  |            | 1       |
      | second old search |            | 2       |
    And the conversation "trip-lyon" titled "Trip to Lyon" holds these web searches:
      | query       | results at           | results |
      | hotels lyon | 2026-11-01T09:00:00Z | 2       |
    When the user opens the web search history
    Then the history lists exactly, in order:
      | conversation id | conversation title | query             | at                   | results |
      | trip-lyon       | Trip to Lyon       | hotels lyon       | 2026-11-01T09:00:00Z | 2       |
      | old-notes       | Old notes          | second old search |                      | 2       |
      | old-notes       | Old notes          | first old search  |                      | 1       |
