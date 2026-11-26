# language: en
@E23-3
Feature: Search scopes in the configuration: what is indexed
  The settings hold named scopes (ADR 0064): an id, a name, and typed
  sources with include/exclude rules, plus the id of the default scope.
  What is indexed is the union of the sources of every scope, each chunk
  once. A configuration written before scopes, with one list of sources,
  is read as the scope "Default" holding them: the same files are indexed,
  nothing is embedded again. The default scope cannot be deleted; deleting
  another scope forgets the sources no other scope uses. Every change of a
  scope starts an indexing pass, and every refusal is an error code.

  Background:
    Given the folder "Notes" holds the files:
      | file           | content                              |
      | budget.md      | # Budget\n\nQuarterly budget review. |
      | trips/lyon.txt | Trip to Lyon in March.               |
    And the file "plan.txt" holds "Plan of the team offsite."

  Scenario: a configuration written before scopes is read as the default scope, and nothing is embedded again
    Given the user chose the sources "Notes" and "plan.txt"
    And the indexer made a pass
    When Kleia reads a configuration file written before scopes, listing the sources "Notes" and "plan.txt"
    Then the configuration has the default scope "Default" holding the sources "Notes" and "plan.txt"
    When the indexer makes a pass
    Then only 0 chunks were embedded by this pass
    And the index holds exactly the files:
      | Notes/budget.md      |
      | Notes/trips/lyon.txt |
      | plan.txt             |

  Scenario: a folder a scope excludes is not indexed
    Given the scope "Default" holds "Notes" without "Notes/trips"
    When the indexer makes a pass
    Then the index holds exactly the files:
      | Notes/budget.md |

  Scenario: a file one scope excludes and another keeps is indexed once
    Given the scope "Default" holds "Notes" without "Notes/trips"
    And the scope "Travel" holds "Notes/trips"
    When the indexer makes a pass
    Then the index holds exactly the files:
      | Notes/budget.md      |
      | Notes/trips/lyon.txt |
    And the index holds 1 chunk of "Notes/trips/lyon.txt"

  Scenario: deleting a scope forgets the sources no other scope uses
    Given the scope "Default" holds "plan.txt"
    And the scope "Work" holds "Notes"
    And the scope "Work" holds "plan.txt"
    And the indexer made a pass
    When the user deletes the scope "Work"
    And the indexer makes a pass
    Then the index holds exactly the files:
      | plan.txt |
