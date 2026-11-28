# language: en
@E30-7
Feature: The Items section of a project
  The page of a project shows the notes, tasks and memories attached to it
  (ADR 0082). The user attaches an item to a project from the Notes, Tasks
  and Memory panels; this section only lists them.

  Scenario: the section lists the project's notes, tasks and memories
    Given the project "Renovation" holds
      | kind   | text                |
      | note   | Plumbing quotes     |
      | task   | Call the plumber    |
      | memory | The plumber is Marc |
    When the user opens the page of the project "Renovation"
    Then the sections show
      | section  | item                |
      | Notes    | Plumbing quotes     |
      | Tasks    | Call the plumber    |
      | Memories | The plumber is Marc |

  Scenario: a project without items says so
    Given the project "Renovation" holds nothing
    When the user opens the page of the project "Renovation"
    Then the Items section says "No note, task or memory is attached to this project yet."

  Scenario: while the items load, the section says so
    Given the items of the project "Renovation" are still loading
    When the user opens the page of the project "Renovation"
    Then the Items section says "Loading the items…"

  Scenario: the section shows a memory attached to the project meanwhile
    Given the project "Renovation" holds nothing
    And the user opened the page of the project "Renovation"
    When the memory "The plumber is Marc" is attached to the project "Renovation"
    Then the sections show
      | section  | item                |
      | Memories | The plumber is Marc |
