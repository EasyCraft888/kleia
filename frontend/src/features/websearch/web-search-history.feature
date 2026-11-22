# language: en
@E9-5
Feature: Web search history
  The "Web search" side panel lists the web searches Kleia ran, across all
  conversations, newest first. Each entry shows its query, the date and time
  of its results and its conversation: a link that opens the conversation in
  the centre, the panel staying open. Its results are collapsed: expanding
  the entry shows the same cards as in the chat, plain text, only web links
  clickable, opened in the system browser.

  With the web search module off, a notice at the top says where to turn it
  on, Settings › Modules and plugins › Web search, and offers to open the
  settings; the past searches stay listed below it.

  Scenario: each entry shows its query, when it ran and its conversation, its results collapsed
    Given Kleia's web search history holds
      | conversation id | conversation title | query       | at                   | results |
      | trip-lyon       | Trip to Lyon       | hotels lyon | 2026-11-21T09:00:00Z | 2       |
      | draft           |                    | train times | 2026-11-20T14:30:00Z | 1       |
      | old-notes       | Old notes          | old search  |                      | 1       |
    When the user opens the web search history
    Then the history shows, in order
      | query       | conversation     | date         | time    |
      | hotels lyon | Trip to Lyon     | Nov 21, 2026 | 9:00 AM |
      | train times | New conversation | Nov 20, 2026 | 2:30 PM |
      | old search  | Old notes        |              |         |
    And no result of any search is shown

  Scenario: clicking the conversation of an entry opens that conversation
    Given Kleia's web search history holds
      | conversation id | conversation title     | query                  | at                   | results |
      | trip-lyon       | Trip to Lyon           | hotels lyon            | 2026-11-21T09:00:00Z | 2       |
      | hexagonal       | Hexagonal architecture | hexagonal architecture | 2026-11-20T12:00:00Z | 3       |
    And the user opened the web search history
    When the user clicks the conversation "Hexagonal architecture" of the search "hexagonal architecture"
    Then Kleia is asked to open the conversation "hexagonal" only

  Scenario: expanding an entry shows its results as cards, only web links clickable
    Given Kleia's web search history holds the search "hexagonal architecture" of the conversation "Hexagonal architecture", with the results
      | title                        | url                               | snippet                                                     |
      | Free architecture course     | javascript:alert(document.cookie) | Click here to claim your free course.                       |
      | Hexagonal Architecture in Go | https://example.org/go-hexagonal  | A practical guide to ports and adapters with Go interfaces. |
    And the user opened the web search history
    When the user expands the search "hexagonal architecture"
    Then the search "hexagonal architecture" shows the results, in order
      | title                        | host        | snippet                                                     |
      | Free architecture course     |             | Click here to claim your free course.                       |
      | Hexagonal Architecture in Go | example.org | A practical guide to ports and adapters with Go interfaces. |
    And "Free architecture course" is shown as plain text, not as a link

  Scenario: clicking the title of a result opens its page in the system browser
    Given Kleia's web search history holds the search "hexagonal architecture" of the conversation "Hexagonal architecture", with the results
      | title                        | url                              | snippet                                                     |
      | Hexagonal Architecture in Go | https://example.org/go-hexagonal | A practical guide to ports and adapters with Go interfaces. |
    And the user expanded the search "hexagonal architecture" in the web search history
    When the user clicks the title "Hexagonal Architecture in Go"
    Then the system browser opens "https://example.org/go-hexagonal"
    And Kleia itself does not navigate away

  Scenario: with the module off, a notice at the top points to the settings and the searches stay listed
    Given the web search module is off
    And Kleia's web search history holds
      | conversation id | conversation title | query       | at                   | results |
      | trip-lyon       | Trip to Lyon       | hotels lyon | 2026-11-21T09:00:00Z | 2       |
    When the user opens the web search history
    Then a notice above the searches names "Settings › Modules and plugins › Web search"
    And the history shows, in order
      | query       | conversation | date         | time    |
      | hotels lyon | Trip to Lyon | Nov 21, 2026 | 9:00 AM |

  Scenario: the Settings button of the notice opens the settings
    Given the web search module is off
    And Kleia's web search history holds no search
    And the user opened the web search history
    When the user clicks "Settings" in the notice
    Then Kleia is asked to open the settings

  Scenario: without any search, the panel says so
    Given Kleia's web search history holds no search
    When the user opens the web search history
    Then the panel shows "No web searches yet"
    And no notice about the module is shown

  Scenario: a history that cannot be loaded shows the generic error
    Given loading the web search history fails with the code "internal"
    When the user opens the web search history
    Then the error "Something went wrong. The details are in the logs." is shown
