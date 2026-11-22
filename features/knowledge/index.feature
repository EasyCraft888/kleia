# language: en
@E16-2
Feature: Knowledge index
  The knowledge index keeps the chunks of the user's sources with their
  vectors, in its own database, knowledge.db, apart from the conversations:
  it is derived data, rebuilt at will. A search merges the chunks nearest to
  the query's vector and the chunks that best match its words (BM25, with
  the tokenizer of the conversation search) with Reciprocal Rank Fusion.

  Every vector of the index comes from one embedding model. A change of
  model empties the index and asks for a rebuild: vectors of two models are
  never compared.

  Background:
    Given an empty knowledge index for the model "fake-embedder" with 64 dimensions
    And the file "/docs/budget.md" is indexed with the chunks:
      | Quarterly budget review for the finance team |
      | Travel expenses of the sales team            |
    And the file "/docs/holiday.md" is indexed with the chunks:
      | Holiday photos from Lyon |
      | Comité des fêtes         |

  Scenario: a search merges the meaning and the words of the query, the most relevant first
    When the index is searched for "budget of the finance team", 3 results at most
    Then the results are, in order:
      | source           | chunk | text                                         |
      | /docs/budget.md  | 1     | Quarterly budget review for the finance team |
      | /docs/budget.md  | 2     | Travel expenses of the sales team            |
      | /docs/holiday.md | 1     | Holiday photos from Lyon                     |

  Scenario: the keyword search ignores case and accents
    When the index is searched by keyword only for "COMITE"
    Then the results are, in order:
      | source           | chunk | text             |
      | /docs/holiday.md | 2     | Comité des fêtes |

  Scenario Outline: the user's input is never read as FTS5 syntax
    When the index is searched by keyword only for "<input>"
    Then the search succeeds

    Examples:
      | input              |
      | "unbalanced        |
      | text:budget        |
      | budget AND NEAR(   |
      | -travel            |
      | ***                |

  Scenario: indexing a source again replaces its chunks
    When the file "/docs/budget.md" is indexed with the chunks:
      | Team offsite agenda |
    And the index is searched by keyword only for "budget"
    Then no result is found
    And the index lists the sources:
      | source           | chunks |
      | /docs/budget.md  | 1      |
      | /docs/holiday.md | 2      |

  Scenario: forgetting a source removes all its chunks and vectors
    When the file "/docs/holiday.md" is forgotten
    And the index is searched for "Holiday photos from Lyon", 8 results at most
    Then no result comes from "/docs/holiday.md"
    And the index lists the sources:
      | source          | chunks |
      | /docs/budget.md | 2      |

  Scenario: the same model keeps the index
    When the index is set to the model "fake-embedder" with 64 dimensions
    Then the index does not ask for a rebuild
    And the index lists the sources:
      | source           | chunks |
      | /docs/budget.md  | 2      |
      | /docs/holiday.md | 2      |

  Scenario: a change of model empties the index and asks for a rebuild
    When the index is set to the model "other-model" with 32 dimensions
    Then the index asks for a rebuild
    And the index lists no source
    And the index reports the model "other-model" with 32 dimensions

  Scenario: vectors of another model are refused
    When a chunk of 32 values is indexed for the file "/docs/other.md"
    Then indexing fails because the vectors come from another model
