# language: en
@E8-7
Feature: Notes view
  The notes view of the interface works on the same notes as the
  assistant's tools. Opening, creating, saving or deleting a note in the view is a
  direct action of the user: no assistant, no security core, no journal. A
  save carries the date of the last update the editor loaded: when the note
  changed since (an edit of the assistant, or another save), the save is
  refused as a conflict and nothing is written. A refusal reaches the
  interface as an error code, never as text. Every write of a note, by the
  user or by the assistant, notifies the interface. It is November 22, 2026,
  09:30 UTC.

  Background:
    Given the notes folder contains the notes:
      | file      | id | title           | updated              | body                |
      | garden.md | n1 | Garden          | 2026-11-20T10:00:00Z | Plant the tulips.   |
      | notary.md | n2 | Call the notary | 2026-11-21T10:00:00Z | Ask about the deed. |

  Scenario: the view lists the notes, the most recent first
    When the user shows the notes in the view
    Then the notes view receives the notes "n2, n1"

  Scenario: the view searches the notes
    When the user searches the notes for "TULIPS" in the view
    Then the notes view receives the hits:
      | id | title  | snippet           |
      | n1 | Garden | Plant the tulips. |

  Scenario: the user opens a note
    When the user opens the note "n1" in the view
    Then the notes view receives the note "n1" titled "Garden", updated "2026-11-20T10:00:00Z", with the body:
      """
      Plant the tulips.
      """

  Scenario: the user creates a note
    When the user creates the note "Groceries" in the view with the body:
      """
      - bread
      """
    Then the notes view receives a new note titled "Groceries", updated "2026-11-22T09:30:00Z"
    And the note file "groceries.md" has the body:
      """
      - bread
      """
    And the interface is notified of 1 note change

  Scenario: the user saves an edit of the note they opened
    When the user saves the note "n1" loaded at "2026-11-20T10:00:00Z" in the view, titled "Garden plan", with the body:
      """
      Plant the tulips in March.
      """
    Then the notes view receives the note "n1" titled "Garden plan", updated "2026-11-22T09:30:00Z", with the body:
      """
      Plant the tulips in March.
      """
    And the note file "garden.md" has the body:
      """
      Plant the tulips in March.
      """
    And the interface is notified of 1 note change

  Scenario: the assistant reads the edit of the user
    Given the user saved the note "n1" loaded at "2026-11-20T10:00:00Z" in the view with the body:
      """
      Plant the tulips and the crocuses.
      """
    When the model reads the note "n1"
    Then the model receives the note "n1" titled "Garden" with the body:
      """
      Plant the tulips and the crocuses.
      """

  Scenario: the assistant finds the text the user added
    Given the user saved the note "n1" loaded at "2026-11-20T10:00:00Z" in the view with the body:
      """
      Plant the tulips and the crocuses.
      """
    When the model searches the notes for "crocuses"
    Then the model receives the note hits:
      | id | title  | snippet                            |
      | n1 | Garden | Plant the tulips and the crocuses. |

  Scenario: a note the assistant changed since it was opened is not overwritten
    Given the model appends to the note "n1":
      """
      Water them weekly.
      """
    When the user saves the note "n1" loaded at "2026-11-20T10:00:00Z" in the view, titled "Garden", with the body:
      """
      Plant the roses.
      """
    Then the notes view is refused with the error code "notes.conflict"
    And the body of the note file "garden.md" reads:
      """
      Plant the tulips.

      Water them weekly.
      """
    And the interface is notified of 1 note change

  Scenario: an edit of the assistant in the same second as the loaded one still conflicts
    Given the note file "today.md" contains:
      """
      ---
      id: n3
      title: Today
      created: 2026-11-22T09:30:00Z
      updated: 2026-11-22T09:30:00Z
      ---
      Buy bread.
      """
    And the model appends to the note "n3":
      """
      Buy milk.
      """
    When the user saves the note "n3" loaded at "2026-11-22T09:30:00Z" in the view, titled "Today", with the body:
      """
      Buy eggs.
      """
    Then the notes view is refused with the error code "notes.conflict"
    And the body of the note file "today.md" reads:
      """
      Buy bread.

      Buy milk.
      """

  Scenario Outline: the view <action> an unknown note: refused
    When the user <action> the unknown note "n9" in the view
    Then the notes view is refused with the error code "notes.not_found"

    Examples:
      | action  |
      | opens   |
      | saves   |
      | deletes |

  Scenario: the user deletes a note
    When the user deletes the note "n1" in the view
    Then the notes view is not refused
    And the notes folder holds only "notary.md"
    And the interface is notified of 1 note change

  Scenario: a note without a title is refused
    When the user creates the note "" in the view with the body:
      """
      - bread
      """
    Then the notes view is refused with the error code "notes.invalid"
    And the notes folder holds only "garden.md, notary.md"
    And the interface is notified of 0 note changes

  Scenario: an edit of the assistant notifies the interface
    When the model appends to the note "n1":
      """
      Water them weekly.
      """
    Then the interface is notified of 1 note change
