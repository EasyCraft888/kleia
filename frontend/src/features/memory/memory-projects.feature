# language: en
@E30-7
Feature: Memories and projects in the memory list
  A memory is attached to a project or to none (ADR 0082). When the user has
  projects, the memory list shows every memory with a project filter (all
  projects, one project, no project) and lets the user move a memory to a
  project.

  Background:
    Given the user has the projects "Renovation" and "Wedding"
    And the memories are
      | id | text                 | project    |
      | 1  | The plumber is Marc  | Renovation |
      | 2  | The venue is in Lyon | Wedding    |
      | 3  | The dentist is Anna  |            |

  Scenario: the project filter keeps the memories of the chosen project
    Given the user opened the memory list
    When the user filters the memories on "Renovation"
    Then the memories listed are "The plumber is Marc"

  Scenario: the user moves a memory to a project
    Given the user opened the memory list
    When the user moves the memory "The dentist is Anna" to "Wedding"
    Then Kleia was asked to move the memory "3" to the project "Wedding"

  Scenario: a filter on a project the user deletes falls back to every memory
    Given the user opened the memory list
    And the user filters the memories on "Renovation"
    When the project "Renovation" is deleted
    Then the project filter shows "All projects"
    And the memories listed are "The plumber is Marc, The venue is in Lyon, The dentist is Anna"

  Scenario: the project filter stays while it filters, even with no project left
    Given the user opened the memory list
    And the user filters the memories on "No project"
    When every project is deleted
    Then the project filter shows "No project"

  Scenario: projects that cannot be read are told, and the memories stay listed
    Given the projects cannot be read
    When the user opens the memory list
    Then the message "Something went wrong. The details are in the logs." is shown
    And the memories listed are "The plumber is Marc, The venue is in Lyon, The dentist is Anna"
