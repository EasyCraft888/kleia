# language: en
@E8-5
Feature: Tasks view
  The tasks view of the interface works on the same task file as the
  assistant's tools. A click in the view is a direct action of the user: it
  changes the task file at once, without the assistant, the security core or
  the journal. A refusal reaches the interface as an error code, never as
  text. Every change of the task file, by the user or by the assistant,
  notifies the interface, so that every tasks view shows the new state.

  Background:
    Given the task file contains:
      """
      # Tasks

      - [ ] Call the notary <!-- id=t1 due=2026-11-30 priority=high -->
      - [x] Renew the passport <!-- id=t2 -->
      """

  Scenario Outline: the view lists the tasks by status: <status>
    When the user shows the <status> tasks in the view
    Then the view receives the task ids "<ids>"

    Examples:
      | status | ids    |
      | open   | t1     |
      | done   | t2     |
      | all    | t1, t2 |

  Scenario: the user adds a task with a due date and a priority
    When the user adds the task "Buy stamps" due "2026-12-01" with priority "low" in the view
    Then the view receives the task:
      | id | title      | done | due        | priority |
      | t3 | Buy stamps | no   | 2026-12-01 | low      |
    And the task file reads:
      """
      # Tasks

      - [ ] Call the notary <!-- id=t1 due=2026-11-30 priority=high -->
      - [x] Renew the passport <!-- id=t2 -->
      - [ ] Buy stamps <!-- id=t3 due=2026-12-01 priority=low -->
      """
    And the interface is notified of 1 task change

  Scenario: the user ticks a task
    When the user ticks the task "t1" in the view
    Then the task file reads:
      """
      # Tasks

      - [x] Call the notary <!-- id=t1 due=2026-11-30 priority=high -->
      - [x] Renew the passport <!-- id=t2 -->
      """
    And the interface is notified of 1 task change

  Scenario: the user unticks a done task
    When the user unticks the task "t2" in the view
    Then the view receives the task:
      | id | title              | done | due | priority |
      | t2 | Renew the passport | no   |     | normal   |
    And the task file reads:
      """
      # Tasks

      - [ ] Call the notary <!-- id=t1 due=2026-11-30 priority=high -->
      - [ ] Renew the passport <!-- id=t2 -->
      """

  Scenario: the user edits a task
    When the user edits the task "t1" in the view with:
      | title    | Call the notary again |
      | due      |                       |
      | priority | normal                |
    Then the task file reads:
      """
      # Tasks

      - [ ] Call the notary again <!-- id=t1 -->
      - [x] Renew the passport <!-- id=t2 -->
      """
    And the interface is notified of 1 task change

  Scenario: the user deletes a task
    When the user deletes the task "t2" in the view
    Then the task file reads:
      """
      # Tasks

      - [ ] Call the notary <!-- id=t1 due=2026-11-30 priority=high -->
      """
    And the interface is notified of 1 task change

  Scenario Outline: the user <action> an unknown task: refused with an error code
    When the user <action> the task "t9" in the view
    Then the view is refused with the error code "tasks.not_found"
    And the interface is notified of 0 task changes

    Examples:
      | action  |
      | ticks   |
      | unticks |
      | edits   |
      | deletes |

  Scenario Outline: an invalid task is refused with an error code: <what>
    When the user adds the task "<title>" due "<due>" with priority "<priority>" in the view
    Then the view is refused with the error code "tasks.invalid"
    And the interface is notified of 0 task changes

    Examples:
      | what             | title      | due        | priority |
      | an empty title   |            |            | normal   |
      | an invalid date  | Buy stamps | 2026-02-30 | normal   |
      | unknown priority | Buy stamps |            | urgent   |

  Scenario: a change by the assistant notifies the interface
    When the model completes the task "t1"
    Then the task call succeeds without asking the user
    And the interface is notified of 1 task change

  Scenario: reading the tasks notifies nothing
    When the model lists the tasks
    Then the interface is notified of 0 task changes
