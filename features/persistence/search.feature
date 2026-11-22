# language: en
Feature: Full-text search in the conversations

  Background:
    Given the following conversations:
      | title         | message                                |
      | Résumé review | List Friday's tasks                    |
      | Follow-ups    | Send Claire the reviewed résumé        |
      | Holidays      | Book a hotel in Lisbon                 |

  @E6-2
  Scenario: the search covers titles and messages
    When the user searches for "resume"
    Then the results are, in order: "Résumé review", "Follow-ups"

  @E6-2
  Scenario: every word of the search must be present
    When the user searches for "claire résumé"
    Then the results are, in order: "Follow-ups"

  @E6-2
  Scenario: the search is fast on a large history
    Given a history of 10000 messages
    When the user searches for "invoice altis"
    Then the results arrive in less than 200 ms
