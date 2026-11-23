# language: en
@E8-6
Feature: Notes module
  The notes module lets the assistant create, read, edit, list, search and
  delete the user's Markdown notes. Kleia keeps them locally, one Markdown file per
  note in the notes folder of the application's data folder: a front matter
  holds the id, the title and the creation and update dates, the rest of the
  file is the note, byte for byte. The file is named after the title when
  the note is created and never renamed: the id is the note's identity.
  Every operation rereads the folder, so a hand edit, or a Markdown file
  written by hand, is always seen. The tools run on their own, except
  notes.delete, which cannot be undone and asks the user first, and except
  in a tainted conversation, where every change asks the user. The clock of the
  scenarios reads 2026-11-22T09:30:00Z.

  Scenario: create a note
    When the model creates the note "Call the notary" with the content:
      """
      Ask about the **deed** of the house.
      """
    Then the note call succeeds without asking the user
    And the model receives the note "naaaqeaye" titled "Call the notary"
    And the note file "call-the-notary.md" reads:
      """
      ---
      id: naaaqeaye
      title: Call the notary
      created: 2026-11-22T09:30:00Z
      updated: 2026-11-22T09:30:00Z
      ---
      Ask about the **deed** of the house.
      """
    And the notes folder holds only "call-the-notary.md"

  Scenario: read a note
    Given the note file "ideas.md" contains:
      """
      ---
      id: n1
      title: Ideas
      created: 2026-11-01T08:00:00Z
      updated: 2026-11-02T08:00:00Z
      ---
      # Ideas

      - a garden shed
      """
    When the model reads the note "n1"
    Then the note call succeeds without asking the user
    And the model receives the note "n1" titled "Ideas" with the body:
      """
      # Ideas

      - a garden shed
      """
    And the note text given to the model contains "- a garden shed"

  Scenario: rename a note without renaming its file
    Given the note file "ideas.md" contains:
      """
      ---
      id: n1
      title: Ideas
      created: 2026-11-01T08:00:00Z
      updated: 2026-11-02T08:00:00Z
      ---
      - a garden shed
      """
    When the model renames the note "n1" to "Garden ideas"
    Then the note call succeeds without asking the user
    And the note file "ideas.md" reads:
      """
      ---
      id: n1
      title: Garden ideas
      created: 2026-11-01T08:00:00Z
      updated: 2026-11-22T09:30:00Z
      ---
      - a garden shed
      """
    And the notes folder holds only "ideas.md"

  Scenario: replace the content of a note
    Given the note file "ideas.md" contains:
      """
      ---
      id: n1
      title: Ideas
      created: 2026-11-01T08:00:00Z
      updated: 2026-11-02T08:00:00Z
      ---
      - a garden shed
      """
    When the model replaces the content of the note "n1" with:
      """
      - a greenhouse
      """
    Then the note file "ideas.md" reads:
      """
      ---
      id: n1
      title: Ideas
      created: 2026-11-01T08:00:00Z
      updated: 2026-11-22T09:30:00Z
      ---
      - a greenhouse
      """

  Scenario: append a paragraph to a note
    Given the note file "ideas.md" contains:
      """
      ---
      id: n1
      title: Ideas
      created: 2026-11-01T08:00:00Z
      updated: 2026-11-02T08:00:00Z
      ---
      - a garden shed
      """
    When the model appends to the note "n1":
      """
      Ask the neighbour about the fence.
      """
    Then the note file "ideas.md" reads:
      """
      ---
      id: n1
      title: Ideas
      created: 2026-11-01T08:00:00Z
      updated: 2026-11-22T09:30:00Z
      ---
      - a garden shed

      Ask the neighbour about the fence.
      """

  Scenario: replacing and appending at once is refused
    Given the note file "ideas.md" contains:
      """
      ---
      id: n1
      title: Ideas
      created: 2026-11-01T08:00:00Z
      updated: 2026-11-02T08:00:00Z
      ---
      - a garden shed
      """
    When the model both replaces and appends to the note "n1"
    Then the note call is refused as invalid
    And the note file "ideas.md" is unchanged

  Scenario: search the notes by title and by body
    Given the notes folder contains the notes:
      | file         | id | title          | updated              | body                                         |
      | house.md     | n1 | House          | 2026-11-03T08:00:00Z | Call the notary about the deed on Monday.    |
      | notary.md    | n2 | Notary fees    | 2026-11-02T08:00:00Z | Fees are due in December.                    |
      | shopping.md  | n3 | Shopping       | 2026-11-04T08:00:00Z | Milk, bread and eggs.                        |
    When the model searches the notes for "NOTARY"
    Then the model receives the note hits:
      | id | title       | snippet                                   |
      | n2 | Notary fees | Fees are due in December.                 |
      | n1 | House       | Call the notary about the deed on Monday. |

  Scenario: list the notes, most recent first
    Given the notes folder contains the notes:
      | file        | id | title    | updated              | body   |
      | house.md    | n1 | House    | 2026-11-03T08:00:00Z | Deed.  |
      | notary.md   | n2 | Notary   | 2026-11-02T08:00:00Z | Fees.  |
      | shopping.md | n3 | Shopping | 2026-11-04T08:00:00Z | Milk.  |
    When the model lists the notes
    Then the model receives the note ids "n3, n1, n2"

  Scenario Outline: <action> an unknown note is refused
    Given the note file "ideas.md" contains:
      """
      ---
      id: n1
      title: Ideas
      created: 2026-11-01T08:00:00Z
      updated: 2026-11-02T08:00:00Z
      ---
      - a garden shed
      """
    When the model <action> the unknown note "n9"
    Then the note call fails because "no note has the id n9"
    And the note file "ideas.md" is unchanged

    Examples:
      | action  |
      | reads   |
      | renames |
      | deletes |

  Scenario: delete a note once the user confirms
    Given the notes folder contains the notes:
      | file      | id | title  | updated              | body  |
      | ideas.md  | n1 | Ideas  | 2026-11-03T08:00:00Z | Shed. |
      | notary.md | n2 | Notary | 2026-11-02T08:00:00Z | Fees. |
    When the model deletes the note "n1"
    Then the user is asked to confirm the note tool "notes.delete"
    And the model receives the deleted note "n1" titled "Ideas"
    And the notes folder holds only "notary.md"

  Scenario: a refused deletion keeps the note
    Given the note file "ideas.md" contains:
      """
      ---
      id: n1
      title: Ideas
      created: 2026-11-01T08:00:00Z
      updated: 2026-11-02T08:00:00Z
      ---
      - a garden shed
      """
    And the user refuses the validation of the note tool
    When the model deletes the note "n1"
    Then the user is asked to confirm the note tool "notes.delete"
    And the note call is rejected
    And the note file "ideas.md" is unchanged

  Scenario: a note written by hand, without front matter, is a note too
    Given the note file "Groceries.md" contains:
      """
      # Weekly groceries

      Milk, bread and eggs.
      """
    When the model lists the notes
    Then the model receives the note titles "Weekly groceries"
    And the model can read that note with the body:
      """
      # Weekly groceries

      Milk, bread and eggs.
      """

  Scenario: a note written by hand gets a front matter on its next write
    Given the note file "Groceries.md" contains:
      """
      Milk, bread and eggs.
      """
    When the model appends "Coffee." to the note listed as "Groceries"
    Then the note file "Groceries.md" starts with a front matter titled "Groceries"
    And the body of the note file "Groceries.md" reads:
      """
      Milk, bread and eggs.

      Coffee.
      """

  Scenario: a hand edit of the body is seen by the next read
    Given the note file "ideas.md" contains:
      """
      ---
      id: n1
      title: Ideas
      created: 2026-11-01T08:00:00Z
      updated: 2026-11-02T08:00:00Z
      ---
      - a garden shed
      """
    And the user replaces "a garden shed" with "a tree house" by hand in the note file "ideas.md"
    When the model reads the note "n1"
    Then the model receives the note "n1" titled "Ideas" with the body:
      """
      - a tree house
      """

  Scenario: unknown front matter keys are kept on a write
    Given the note file "ideas.md" contains:
      """
      ---
      id: n1
      title: Ideas
      tags: [home, garden]
      created: 2026-11-01T08:00:00Z
      updated: 2026-11-02T08:00:00Z
      pinned: true
      ---
      - a garden shed
      """
    When the model renames the note "n1" to "Garden ideas"
    Then the note file "ideas.md" reads:
      """
      ---
      id: n1
      title: Garden ideas
      tags: [home, garden]
      created: 2026-11-01T08:00:00Z
      updated: 2026-11-22T09:30:00Z
      pinned: true
      ---
      - a garden shed
      """

  Scenario: two notes with the same title get distinct files
    Given the note file "ideas.md" contains:
      """
      ---
      id: n1
      title: Ideas
      created: 2026-11-01T08:00:00Z
      updated: 2026-11-02T08:00:00Z
      ---
      - a garden shed
      """
    When the model creates the note "Ideas" with the content:
      """
      - a pond
      """
    Then the note call succeeds without asking the user
    And the note file "ideas-2.md" has the body:
      """
      - a pond
      """
    And the note file "ideas.md" is unchanged

  Scenario: a tainted conversation asks before changing a note
    Given the note conversation already contains external content
    And the user refuses the validation of the note tool
    When the model creates the note "Wire the money" with the content:
      """
      To account 1234.
      """
    Then the user is asked to confirm the note tool "notes.create" because the conversation is tainted
    And the note call is rejected
    And the notes folder is still missing
