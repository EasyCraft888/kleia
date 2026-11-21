# language: en
@E8-4
Feature: Tasks module
  The tasks module lets the assistant add, list, edit, complete and delete
  the user's tasks. They live in one local Markdown file, tasks.md in the
  application's data folder, readable and editable by hand: one task per
  line, a checkbox, the title, then a comment holding its id, its due date
  and its priority. Every operation rereads the file, so a hand edit is
  always seen; lines that are not tasks are kept as they are, in place.
  A write is atomic: the file is either the old one or the new one. The
  tools run on their own, except in a tainted conversation, where every
  change asks the user.

  Scenario: add a task with a due date and a priority
    When the model adds the task "Call the notary" due "2026-11-30" with priority "high"
    Then the task call succeeds without asking the user
    And the task result is:
      | id | title           | done | due        | priority |
      | t1 | Call the notary | no   | 2026-11-30 | high     |
    And the task file reads:
      """
      # Tasks

      - [ ] Call the notary <!-- id=t1 due=2026-11-30 priority=high -->
      """

  Scenario: a task with only a title has the normal priority and no due date
    Given the task file contains:
      """
      # Tasks

      - [ ] Call the notary <!-- id=t1 due=2026-11-30 priority=high -->
      """
    When the model adds the task "Buy stamps"
    Then the task result is:
      | id | title      | done | due | priority |
      | t2 | Buy stamps | no   |     | normal   |
    And the task file reads:
      """
      # Tasks

      - [ ] Call the notary <!-- id=t1 due=2026-11-30 priority=high -->
      - [ ] Buy stamps <!-- id=t2 -->
      """

  Scenario Outline: list the tasks by status: <status>
    Given the task file contains:
      """
      # Tasks

      - [ ] Call the notary <!-- id=t1 due=2026-11-30 priority=high -->
      - [x] Renew the passport <!-- id=t2 -->
      - [ ] Buy stamps <!-- id=t3 priority=low -->
      """
    When the model lists the <status> tasks
    Then the model receives the task ids "<ids>"

    Examples:
      | status | ids        |
      | open   | t1, t3     |
      | done   | t2         |
      | all    | t1, t2, t3 |

  Scenario: the list shows the open tasks by default
    Given the task file contains:
      """
      - [ ] Call the notary <!-- id=t1 -->
      - [x] Renew the passport <!-- id=t2 -->
      """
    When the model lists the tasks
    Then the model receives the task ids "t1"

  Scenario: edit the title, the priority and clear the due date of a task
    Given the task file contains:
      """
      # Tasks

      - [ ] Call the notary <!-- id=t1 due=2026-11-30 priority=high -->
      """
    When the model updates the task "t1" with:
      | title    | Call the notary about the house |
      | due      |                                 |
      | priority | low                             |
    Then the task result is:
      | id | title                           | done | due | priority |
      | t1 | Call the notary about the house | no   |     | low      |
    And the task file reads:
      """
      # Tasks

      - [ ] Call the notary about the house <!-- id=t1 priority=low -->
      """

  Scenario: complete a task
    Given the task file contains:
      """
      - [ ] Call the notary <!-- id=t1 due=2026-11-30 -->
      """
    When the model completes the task "t1"
    Then the task file reads:
      """
      - [x] Call the notary <!-- id=t1 due=2026-11-30 -->
      """

  Scenario: reopen a done task
    Given the task file contains:
      """
      - [x] Call the notary <!-- id=t1 -->
      """
    When the model reopens the task "t1"
    Then the task result is:
      | id | title           | done | due | priority |
      | t1 | Call the notary | no   |     | normal   |
    And the task file reads:
      """
      - [ ] Call the notary <!-- id=t1 -->
      """

  Scenario: delete a task
    Given the task file contains:
      """
      # Tasks

      - [ ] Call the notary <!-- id=t1 -->
      - [ ] Buy stamps <!-- id=t2 -->
      """
    When the model deletes the task "t1"
    Then the task file reads:
      """
      # Tasks

      - [ ] Buy stamps <!-- id=t2 -->
      """

  Scenario Outline: <action> an unknown task is refused
    Given the task file contains:
      """
      - [ ] Call the notary <!-- id=t1 -->
      """
    When the model <action> the task "t9"
    Then the task call fails because "no task has the id t9"
    And the task file reads:
      """
      - [ ] Call the notary <!-- id=t1 -->
      """

    Examples:
      | action    |
      | completes |
      | reopens   |
      | deletes   |
      | renames   |

  Scenario: a hand edit is seen by the next list
    Given the task file contains:
      """
      - [ ] Call the notary <!-- id=t1 -->
      """
    And the user ticks "Call the notary" by hand in the task file
    And the user adds the line "- [ ] Water the plants" by hand in the task file
    When the model lists all the tasks
    Then the task result is:
      | id | title            | done | due | priority |
      | t1 | Call the notary  | yes  |     | normal   |
      | t2 | Water the plants | no   |     | normal   |

  Scenario: the lines that are not tasks are kept in place
    Given the task file contains:
      """
      # My tasks

      Things to do before the move.

      - [ ] Call the notary <!-- id=t1 owner=anna -->
      - [ ] Water the plants

      ## Someday
      - [ ] Learn the cello <!-- id=t4 -->
      """
    When the model completes the task "t1"
    Then the task file reads:
      """
      # My tasks

      Things to do before the move.

      - [x] Call the notary <!-- id=t1 owner=anna -->
      - [ ] Water the plants <!-- id=t5 -->

      ## Someday
      - [ ] Learn the cello <!-- id=t4 -->
      """

  Scenario: a write leaves no temporary file
    Given the task file contains:
      """
      - [ ] Call the notary <!-- id=t1 -->
      """
    When the model adds the task "Buy stamps"
    Then the task call succeeds without asking the user
    And the data folder holds only the task file

  Scenario: a tainted conversation asks before changing a task
    Given the task conversation already contains external content
    And the user refuses the validation of the task tool
    When the model adds the task "Wire the money"
    Then the user is asked to confirm the task tool "tasks.add" because the conversation is tainted
    And the task call is rejected
    And the task file is still missing
