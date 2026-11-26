# language: en
@E23-2
Feature: Typed sources and filtered search in the knowledge index
  The index holds sources of every kind of ADR 0064 — file, note, email,
  contact, event, conversation, memory — and each chunk keeps what its
  source tells of it: an account, its folders (several for a mail under
  several labels, ADR 0068), a sender and its domain, a date. A search can
  take a filter (kinds, references, metadata predicates, a date range),
  applied to both the vector and the keyword lists before they are fused:
  a filtered search never returns a chunk outside the filter, whatever its
  score. The same scenarios run on the SQLite and on the Qdrant index.

  Background:
    Given an empty knowledge index for the model "fake-embedder" with 64 dimensions
    And the file "/docs/budget.md" is indexed with the chunks:
      | Budget review for the finance team |
    And the email "msg-1" is indexed with the account "work", the folder "INBOX", the sender "boss@corp.example" and the date "2026-03-01":
      | Budget approval for the finance team |
    And the email "msg-2" is indexed with the account "home", the folder "Archive", the sender "friend@mail.example" and the date "2025-06-10":
      | Budget for the holiday trip |
    And the note "n-1" is indexed with the chunks:
      | Budget notes for the next meeting |

  Scenario Outline: every kind of source of the ADR is accepted
    When a source of kind "<kind>" with the reference "ref-1" is indexed with the chunk "Some text"
    Then the index lists a source of kind "<kind>" with the reference "ref-1"

    Examples:
      | kind         |
      | file         |
      | note         |
      | email        |
      | contact      |
      | event        |
      | conversation |
      | memory       |

  Scenario: a source of an unknown kind is refused
    When a source of kind "fax" with the reference "ref-1" is indexed with the chunk "Some text"
    Then indexing fails because the kind is unknown

  Scenario: a search filtered by kind returns only that kind
    When the index is searched for "budget", 8 results at most, in the kinds "email"
    Then the results come from:
      | kind  | source |
      | email | msg-1  |
      | email | msg-2  |

  Scenario: a search filtered by reference returns only those sources
    When the index is searched for "budget", 8 results at most, in the file "/docs/budget.md" and the note "n-1"
    Then the results come from:
      | kind | source          |
      | file | /docs/budget.md |
      | note | n-1             |

  Scenario: a metadata predicate keeps the chunks whose field is among its values
    When the index is searched for "budget", 8 results at most, in the emails of the account "work"
    Then the results come from:
      | kind  | source |
      | email | msg-1  |

  Scenario: a negated predicate drops the chunks whose field is among its values
    When the index is searched for "budget", 8 results at most, in the emails not from "boss@corp.example"
    Then the results come from:
      | kind  | source |
      | email | msg-2  |

  Scenario: a date range keeps the chunks dated inside it, never those with no date
    When the index is searched for "budget", 8 results at most, in every kind, from "2026-01-01" to "2026-12-31"
    Then the results come from:
      | kind  | source |
      | email | msg-1  |

  Scenario: a filter with no clause finds nothing
    When the index is searched for "budget", 8 results at most, with a filter of no clause
    Then no result is found

  Scenario: a search returns the metadata of the chunks it finds
    When the index is searched for "Budget approval for the finance team", 1 results at most, in the kinds "email"
    Then the first result has the account "work", the folder "INBOX", the sender "boss@corp.example" and the date "2026-03-01"

  Scenario: a filtered search finds the chunks inside the filter even when many outside score higher
    Given the file "/docs/many.md" is indexed with 30 chunks "Quarterly budget review"
    When the index is searched for "Quarterly budget review", 3 results at most, in the kinds "note"
    Then the results come from:
      | kind | source |
      | note | n-1    |

  Scenario: a filtered search never returns a chunk outside the filter, whatever its score
    When the index is searched for "Budget review for the finance team", 50 results at most, in the kinds "email, note"
    Then no result comes from "/docs/budget.md"

  @E23-4
  Scenario: a clause's date applies to its own kind only
    When the index is searched for "budget", 8 results at most, in the emails since "2026-01-01" and the notes
    Then the results come from:
      | kind  | source |
      | email | msg-1  |
      | note  | n-1    |

  @E24-3
  Scenario: a mail in several folders is kept by any of them, and dropped by any excluded one
    Given the email "msg-3" is indexed with the account "work", the folders "INBOX, Projects", the sender "ana@corp.example" and the date "2026-04-01":
      | Budget of the projects for the finance team |
    When the index is searched for "budget", 8 results at most, in the emails in the folder "Projects"
    Then the results come from:
      | kind  | source |
      | email | msg-3  |
    When the index is searched for "budget", 8 results at most, in the emails not in the folder "Projects"
    Then the results come from:
      | kind  | source |
      | email | msg-1  |
      | email | msg-2  |

  @E24-3
  Scenario: a sender domain keeps the mails from that domain, or drops them
    When the index is searched for "budget", 8 results at most, in the emails from the domain "corp.example"
    Then the results come from:
      | kind  | source |
      | email | msg-1  |
    When the index is searched for "budget", 8 results at most, in the emails not from the domain "corp.example"
    Then the results come from:
      | kind  | source |
      | email | msg-2  |
