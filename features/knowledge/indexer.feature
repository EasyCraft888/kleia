# language: en
@E16-6
Feature: Background indexer
  The knowledge module indexes, in the background, only the files and
  folders the user chose in the settings. Text and Markdown files are split
  into chunks and embedded in batches. Every path goes through fsguard: a
  source that contains Kleia's own folders never indexes them, hidden
  folders are skipped, and a link cannot lead outside the sources.

  Only files whose content changed are embedded again, and each file is
  stored as soon as it is embedded, so an indexing stopped by a restart
  resumes with the files left. A deleted file, or a source the user
  removed, has its chunks forgotten. The progress is an event for the
  interface.

  The scenarios run the real index and fsguard, with the deterministic fake
  embedder.

  Background:
    Given the folder "Notes" holds the files:
      | file           | content                                      |
      | budget.md      | # Budget\n\nQuarterly budget review.         |
      | trips/lyon.txt | Trip to Lyon in March.                       |
      | photo.png      | not text                                     |
      | .git/HEAD.md   | a hidden folder                              |
    And the file "plan.txt" holds "Plan of the team offsite."
    And the file "elsewhere.md" holds "Not chosen by the user."
    And Kleia's data folder is inside "Notes"
    And the user chose the sources "Notes" and "plan.txt"

  Scenario: only the text files of the chosen sources are indexed
    When the indexer makes a pass
    Then the index holds exactly the files:
      | Notes/budget.md      |
      | Notes/trips/lyon.txt |
      | plan.txt             |
    And no file of Kleia's data folder is indexed
    And the indexer reports 3 files, 3 up to date, idle

  Scenario: the chunks are embedded in batches, as documents
    Given the embedder takes 2 chunks per request
    When the indexer makes a pass
    Then every embedding request held at most 2 chunks, all documents

  Scenario: an unchanged file is not embedded again, a changed one is
    Given the indexer made a pass
    When the file "plan.txt" now holds "New plan of the offsite."
    And the indexer makes a pass
    Then only 1 chunk was embedded by this pass
    And a search of the index for "new plan" finds "New plan of the offsite." in "plan.txt"

  Scenario: an indexing stopped half-way resumes with the files left after a restart
    Given the embedder fails after 1 file
    And the indexer made a pass
    And the indexer reports a failure with the code "knowledge.embedder_unavailable"
    When Kleia restarts with a working embedder
    And the indexer makes a pass
    Then only 2 chunks were embedded by this pass
    And the index holds exactly the files:
      | Notes/budget.md      |
      | Notes/trips/lyon.txt |
      | plan.txt             |

  Scenario: a deleted file is forgotten
    Given the indexer made a pass
    When the file "Notes/trips/lyon.txt" is deleted
    And the indexer makes a pass
    Then a search of the index for "Lyon" finds nothing from "Notes/trips/lyon.txt"

  Scenario: a source the user removes is forgotten
    Given the indexer made a pass
    When the user removes the source "Notes"
    And the indexer makes a pass
    Then the index holds exactly the files:
      | plan.txt |

  Scenario: the progress is emitted for the interface
    When the indexer makes a pass
    Then the progress events went from "indexing" to "idle", naming each file being embedded
