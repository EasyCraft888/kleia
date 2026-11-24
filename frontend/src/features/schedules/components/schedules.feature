# language: en
@E22-2
Feature: Schedules panel
  The Schedules panel shows one list: the missed and delivered lines first,
  the oldest due time first, then the upcoming ones, the soonest first.
  Each line shows its text, its local time, its state, and only the actions
  its state allows: an upcoming line can be cancelled; a missed one can be
  run, dismissed or cancelled; a delivered reminder can be dismissed. An
  agent line says so and leads to its conversation. The form creates a
  reminder only, once at a local time or repeating on a cron expression;
  the panel sends what the user typed as it is, and Kleia checks it. Every
  action acts at once, without confirmation, and the panel shows what
  Kleia lists after it signals a change. Today is Monday November 23,
  2026, 09:00, local time.

  Background:
    Given Kleia holds the schedules:
      | id | kind       | text               | due              | cron      | phase   | conversation |
      | s1 | reminder   | Call the bank      | 2026-11-23T08:30 |           | missed  |              |
      | s2 | reminder   | Water the plants   | 2026-11-23T08:00 |           | fired   |              |
      | s3 | reminder   | Weekly review      | 2026-11-30T09:00 | 0 9 * * 1 | pending |              |
      | s4 | agent_turn | Summarise my inbox | 2026-11-24T08:00 |           | pending | c1           |
      | s5 | reminder   | Pay the rent       | 2026-11-23T10:00 |           | pending |              |

  Scenario: each line shows its state and only the actions its state allows
    When the user opens the schedules panel
    Then the panel lists, in this order:
      | text               | state     | actions                   |
      | Water the plants   | Delivered | Dismiss                   |
      | Call the bank      | Missed    | Run, Dismiss, Cancel      |
      | Pay the rent       |           | Cancel                    |
      | Summarise my inbox |           | Cancel, Open conversation |
      | Weekly review      |           | Cancel                    |
    And "Water the plants" shows its due time "Nov 23, 2026" at "08:00"
    And "Weekly review" shows the cron "0 9 * * 1" and its next time "Nov 30, 2026" at "09:00"
    And only "Summarise my inbox" carries the badge "Agent"

  Scenario: an agent line leads to its conversation
    Given the user opened the schedules panel
    When the user clicks "Open conversation" on "Summarise my inbox"
    Then the conversation "c1" is opened

  Scenario: without any schedule, the panel says so
    Given Kleia holds no schedule
    When the user opens the schedules panel
    Then the panel shows "No schedule yet."

  Scenario: a reminder created once sends the local time as typed
    Given the user opened the schedules panel
    When the user adds the reminder "Call the plumber" once at "2026-11-24T09:00"
    Then Kleia was asked to create the reminder "Call the plumber" at "2026-11-24T09:00"

  Scenario: a repeating reminder sends the cron expression as typed
    Given the user opened the schedules panel
    When the user adds the reminder "Stretch" repeating on "*/30 9-17 * * 1-5"
    Then Kleia was asked to create the reminder "Stretch" with the cron "*/30 9-17 * * 1-5"

  Scenario: an invalid cron expression is refused with its translated message
    Given creating a repeating reminder fails with the code "schedule.cron_invalid"
    And the user opened the schedules panel
    When the user adds the reminder "Stretch" repeating on "every weekday"
    Then the form shows the error "This cron expression is not valid: use five fields, such as 0 9 * * 1."

  Scenario: running a missed reminder shows it delivered once Kleia signals the change
    Given the user opened the schedules panel
    And after the next action Kleia lists "Call the bank" as delivered
    When the user clicks "Run" on "Call the bank"
    Then Kleia was asked to run "s1"
    And "Call the bank" shows the state "Delivered"

  Scenario Outline: cancelling or dismissing a line removes it once Kleia signals the change
    Given the user opened the schedules panel
    And after the next action Kleia no longer lists "<text>"
    When the user clicks "<action>" on "<text>"
    Then Kleia was asked to <verb> "<id>"
    And "<text>" is no longer listed

    Examples:
      | action  | verb    | text             | id |
      | Cancel  | cancel  | Pay the rent     | s5 |
      | Dismiss | dismiss | Call the bank    | s1 |
      | Dismiss | dismiss | Water the plants | s2 |

  Scenario: a refused action is reported, then the list is read again
    Given running "s1" fails with the code "schedule.state"
    And the user opened the schedules panel
    When the user clicks "Run" on "Call the bank"
    Then the panel shows an error
    And the list was read again from Kleia

  Scenario: the panel is translated
    When the user opens the schedules panel in "fr"
    Then "Call the bank" shows the state "Manquée" with the actions "Lancer, Écarter, Annuler"
