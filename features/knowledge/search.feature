# language: en
@E16-7
Feature: knowledge.search tool
  The knowledge module gives the model "knowledge.search": a query in
  natural language finds the passages of the user's indexed files, by
  meaning and by keyword. Each passage comes with the file it is from.

  It is a Command built by the security core (policy → Command → journal)
  and registered with the module, on by default. It is read-only and runs
  on its own by default: it reads only what the user chose to index. Its
  passages are file content, which anyone may have written, so they are
  untrusted: once the model has read them, the conversation is tainted and
  the contamination banner shows.

  Background:
    Given the indexed file "/Users/me/Notes/budget.md" holds the passages:
      | Quarterly budget review for the finance team |
      | Travel expenses of the sales team            |
    And the indexed file "/Users/me/Notes/lyon.txt" holds the passages:
      | Trip to Lyon in March |

  Scenario: the model receives the passages with the file they come from
    Given the model searches the knowledge for "budget of the finance team", 2 passages at most, then answers "Here it is."
    When the user writes to Kleia "What did we say about the budget?"
    Then the model receives the knowledge result:
      """
      1. /Users/me/Notes/budget.md (passage 1)
      Quarterly budget review for the finance team

      2. /Users/me/Notes/budget.md (passage 2)
      Travel expenses of the sales team
      """
    And the result view receives 2 passages, the first from "/Users/me/Notes/budget.md"

  Scenario: the search runs on its own, is journaled, and taints the conversation
    Given the model searches the knowledge for "Lyon", 5 passages at most, then answers "Found it."
    When the user writes to Kleia "When is the Lyon trip?"
    Then no confirmation was asked for the knowledge search
    And the journal records "knowledge.search" as run automatically
    And the conversation is tainted by the knowledge search

  Scenario: the tool is read-only and its output untrusted
    Then the registry offers "knowledge.search", read-only, with an untrusted output

  Scenario Outline: invalid arguments fail with the code command.invalid_arguments
    When the knowledge search is called with the arguments <arguments>
    Then the knowledge search fails with the code "command.invalid_arguments"

    Examples:
      | arguments                     |
      | {}                            |
      | {"query": ""}                 |
      | {"query": "budget", "limit": 0} |
      | {"query": "budget", "page": 2}  |

  Scenario: a rule of the user wins over the default level
    Given the user's rule sets "knowledge.search" to "confirm"
    And the model searches the knowledge for "Lyon", 5 passages at most, then answers "Found it."
    When the user writes to Kleia "When is the Lyon trip?"
    Then the knowledge search asked the user first
