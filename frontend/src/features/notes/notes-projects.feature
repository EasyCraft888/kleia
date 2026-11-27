# language: en
@E30-7
Feature: Notes and projects in the notes panel
  A note is attached to a project or to none (ADR 0082). When the user has
  projects, the notes panel lists every note with a project filter (all
  projects, one project, no project) and lets the user move a note to a
  project. "No project" includes a note whose project was deleted.

  Background:
    Given the user has the projects "Renovation" and "Wedding"
    And the notes are
      | id | title           | project    |
      | n1 | Plumbing quotes | Renovation |
      | n2 | Guest list      | Wedding    |
      | n3 | Pasta recipes   |            |
      | n4 | Old plans       | deleted    |

  Scenario: the panel lists every note, whatever its project
    When the user opens the notes panel
    Then the notes listed are "Plumbing quotes, Guest list, Pasta recipes, Old plans"

  Scenario Outline: the project filter keeps the notes of the chosen project
    Given the user opened the notes panel
    When the user filters the notes on "<choice>"
    Then the notes listed are "<notes>"

    Examples:
      | choice     | notes                    |
      | Renovation | Plumbing quotes          |
      | No project | Pasta recipes, Old plans |

  Scenario: the user moves a note to a project
    Given the user opened the notes panel
    When the user moves the note "Pasta recipes" to "Renovation"
    Then Kleia was asked to move the note "n3" to the project "Renovation"
