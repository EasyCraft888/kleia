# language: en
@E30-7
Feature: Tasks and projects in the tasks panel
  A task is attached to a project or to none (ADR 0082). When the user has
  projects, the tasks panel lists every task with a project filter (all
  projects, one project, no project) and lets the user move a task to a
  project. "No project" includes a task whose project was deleted.

  Background:
    Given the user has the projects "Renovation" and "Wedding"
    And the tasks are
      | id | title            | project    |
      | t1 | Call the plumber | Renovation |
      | t2 | Book the venue   | Wedding    |
      | t3 | Water the plants |            |
      | t4 | Sell the van     | deleted    |

  Scenario Outline: the project filter keeps the tasks of the chosen project
    Given the user opened the tasks panel
    When the user filters the tasks on "<choice>"
    Then the tasks listed are "<tasks>"

    Examples:
      | choice       | tasks                                                       |
      | All projects | Call the plumber, Book the venue, Water the plants, Sell the van |
      | Wedding      | Book the venue                                              |
      | No project   | Water the plants, Sell the van                              |

  Scenario: the user moves a task out of its project
    Given the user opened the tasks panel
    When the user moves the task "Call the plumber" to "No project"
    Then Kleia was asked to move the task "t1" to no project
