# language: en
@E23-4
Feature: knowledge.search limited to the active scope
  knowledge.search only ever returns what the active scope holds (ADR
  0064). The core resolves the active scope — the default one for now —
  and passes it to the index as a filter: the model cannot name another
  scope, and never reads one. The tool's arguments may narrow the search
  inside the scope, by kind of source and by date range, never widen it.
  The passages stay untrusted output and taint the conversation.

  Background:
    Given the indexed file "/Users/me/Notes/budget.md" holds the passages:
      | Quarterly budget review for the finance team |
    And the indexed file "/Users/me/Private/salary.md" holds the passages:
      | Budget of my salary |
    And the indexed email "msg-1" of the account "pro", dated "2026-03-01", holds the passage "Budget approval from the board"
    And the indexed email "msg-2" of the account "home", dated "2026-03-02", holds the passage "Budget of the holidays"
    And the active scope holds the folder "/Users/me/Notes" and the emails of the account "pro"

  Scenario: the search returns only what the active scope holds, whatever the score
    When the knowledge search is called with the arguments {"query": "Budget of my salary", "limit": 20}
    Then the knowledge search finds passages from:
      | kind  | source                    |
      | file  | /Users/me/Notes/budget.md |
      | email | msg-1                     |

  Scenario: the kinds narrow the search inside the scope
    When the knowledge search is called with the arguments {"query": "budget", "kinds": ["email"]}
    Then the knowledge search finds passages from:
      | kind  | source |
      | email | msg-1  |

  Scenario: a kind the scope does not hold finds nothing, never something else
    When the knowledge search is called with the arguments {"query": "budget", "kinds": ["note"]}
    Then the knowledge search answers "No passage matches budget."

  Scenario: a date range keeps the dated passages inside it
    When the knowledge search is called with the arguments {"query": "budget", "from": "2026-03-01", "to": "2026-03-01"}
    Then the knowledge search finds passages from:
      | kind  | source |
      | email | msg-1  |

  Scenario: an active scope with no source finds nothing
    Given the active scope holds nothing
    When the knowledge search is called with the arguments {"query": "budget"}
    Then the knowledge search answers "No passage matches budget."

  Scenario Outline: the model cannot name a scope nor widen the search
    When the knowledge search is called with the arguments <arguments>
    Then the knowledge search fails with the code "command.invalid_arguments"

    Examples:
      | arguments                                 |
      | {"query": "budget", "scope": "work"}      |
      | {"query": "budget", "kinds": ["fax"]}     |
      | {"query": "budget", "kinds": []}          |
      | {"query": "budget", "from": "March"}      |
      | {"query": "budget", "to": "2026-02-30"}   |

  Scenario: the passages of the scope taint the conversation
    Given the model searches the knowledge for "budget", 5 passages at most, then answers "Found it."
    When the user writes to Kleia "What about the budget?"
    Then the conversation is tainted by the knowledge search
