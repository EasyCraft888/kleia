# language: en
@E9-3
Feature: Web search results
  In the chat, the expanded block of a web search shows its results as
  cards: the title, the host of its source and the snippet. Clicking a title
  opens the page in the system browser, never inside Kleia. Only web links
  (http or https) are clickable: anything else stays plain text.

  Scenario: each result shows its title, the host of its source and its snippet
    Given the search for "hexagonal architecture" returned the results
      | title                             | url                                                              | snippet                                                     |
      | Hexagonal architecture (software) | https://en.wikipedia.org/wiki/Hexagonal_architecture_(software) | The hexagonal architecture is an architectural pattern.     |
      | Hexagonal Architecture in Go      | https://example.org/go-hexagonal                                 | A practical guide to ports and adapters with Go interfaces. |
    When the user looks at the results
    Then the results show, in order
      | title                             | host             | snippet                                                     |
      | Hexagonal architecture (software) | en.wikipedia.org | The hexagonal architecture is an architectural pattern.     |
      | Hexagonal Architecture in Go      | example.org      | A practical guide to ports and adapters with Go interfaces. |

  Scenario: clicking a title opens its page in the system browser
    Given the search for "hexagonal architecture" returned the results
      | title                        | url                              | snippet                                                     |
      | Hexagonal Architecture in Go | https://example.org/go-hexagonal | A practical guide to ports and adapters with Go interfaces. |
    When the user clicks the title "Hexagonal Architecture in Go"
    Then the system browser opens "https://example.org/go-hexagonal"
    And Kleia itself does not navigate away

  Scenario: a result whose link is not a web link is shown as plain text
    Given the search for "hexagonal architecture" returned the results
      | title                        | url                                | snippet                                                     |
      | Free architecture course     | javascript:alert(document.cookie) | Click here to claim your free course.                       |
      | Hexagonal Architecture in Go | https://example.org/go-hexagonal   | A practical guide to ports and adapters with Go interfaces. |
    When the user looks at the results
    Then "Free architecture course" is shown as plain text, not as a link
    And "Hexagonal Architecture in Go" is a link

  Scenario: a search without results says so
    Given the search for "zzqx unknown topic" returned no results
    When the user looks at the results
    Then the results show "No results for “zzqx unknown topic”"
