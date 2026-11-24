# language: en
@E22-2
Feature: The schedules screen
  The user sees the schedules on the Schedules screen: the upcoming ones,
  the missed ones and the delivered reminders kept until dismissed. From
  the screen the user creates a reminder, at a local time or as a
  five-field cron expression; an agent schedule is created only from a
  conversation. The user cancels a schedule, dismisses a missed or
  delivered one, and runs a missed one: running inserts one job at once,
  with no grace wait, and the worker delivers it. A refused action comes
  back as an error code, never as text. Times are local wall times, sent
  back with their offset. The clock reads Monday 23 November 2026, 09:00,
  local time, when each scenario begins.

  Scenario: the user creates a reminder at a local time
    When the user creates on the schedules screen the reminder "Call the bank" at "2026-11-23T09:30"
    Then the schedules screen lists:
      | text          | kind     | phase   | due              | cron |
      | Call the bank | reminder | pending | 2026-11-23T09:30 |      |

  Scenario: the user creates a repeating reminder with a cron expression
    When the user creates on the schedules screen the reminder "Weekly review" with the cron "0 9 * * 1"
    Then the schedules screen lists:
      | text          | kind     | phase   | due              | cron      |
      | Weekly review | reminder | pending | 2026-11-30T09:00 | 0 9 * * 1 |

  Scenario: a cron expression that is not five plain fields is refused on the screen
    When the user creates on the schedules screen the reminder "Weekly review" with the cron "@daily"
    Then the schedules screen refuses with the error code "schedule.cron_invalid"
    And no schedule and no job are written

  Scenario: a time already past is refused on the screen
    When the user creates on the schedules screen the reminder "Call the bank" at "2026-11-23T08:30"
    Then the schedules screen refuses with the error code "schedule.time_past"
    And no schedule and no job are written

  Scenario: a local time the clocks skip is refused on the screen
    Given the machine's time zone is "Europe/Paris"
    When the user creates on the schedules screen the reminder "Call the bank" at "2027-03-28T02:30"
    Then the schedules screen refuses with the error code "schedule.time_nonexistent"
    And no schedule and no job are written

  Scenario: pending, missed and delivered schedules are listed
    Given the user scheduled the reminder "Call the bank" at 09:01
    And the user scheduled the reminder "Water the plants" at 09:05
    And the user scheduled the reminder "Pay the rent" at 09:30
    And Kleia is running
    And the clock reaches 09:01
    And within 30 seconds the reminder "Call the bank" is delivered
    And the machine sleeps and the clock jumps to 09:10 at once
    When the user opens the schedules screen
    Then the schedules screen lists:
      | text             | kind     | phase   | due              | cron |
      | Call the bank    | reminder | fired   | 2026-11-23T09:01 |      |
      | Water the plants | reminder | missed  | 2026-11-23T09:05 |      |
      | Pay the rent     | reminder | pending | 2026-11-23T09:30 |      |

  Scenario: a cancelled schedule disappears from the screen and is never delivered
    Given the user scheduled the reminder "Call the bank" at 09:01
    And the user scheduled the reminder "Water the plants" at 09:01
    And Kleia is running
    When the user cancels "Water the plants" on the schedules screen
    Then the schedules screen lists:
      | text          | kind     | phase   | due              | cron |
      | Call the bank | reminder | pending | 2026-11-23T09:01 |      |
    And once the clock reaches 09:01, only the reminder "Call the bank" is delivered
    And the schedule "Water the plants" has no job

  Scenario: dismissing a missed one-shot reminder deletes it
    Given the user scheduled the reminder "Call the bank" at 09:01
    And Kleia stays closed until 09:10
    And Kleia starts
    And the schedule "Call the bank" is missed
    When the user dismisses "Call the bank" on the schedules screen
    Then the schedules screen lists no schedule
    And the schedule "Call the bank" is no longer stored
    And the schedule "Call the bank" has no job

  Scenario: dismissing a missed cron moves it to its next future occurrence
    Given the user scheduled the reminder "Stand-up" with the cron "5 9 * * *"
    And Kleia stays closed until 09:10
    And Kleia starts
    And the schedule "Stand-up" is missed
    When the user dismisses "Stand-up" on the schedules screen
    Then the schedules screen lists:
      | text     | kind     | phase   | due              | cron      |
      | Stand-up | reminder | pending | 2026-11-24T09:05 | 5 9 * * * |
    And the schedule "Stand-up" has no job

  Scenario: dismissing a delivered reminder deletes it
    Given the user scheduled the reminder "Call the bank" at 09:01
    And Kleia is running
    And the clock reaches 09:01
    And within 30 seconds the reminder "Call the bank" is delivered
    And the schedule "Call the bank" is fired
    When the user dismisses "Call the bank" on the schedules screen
    Then the schedules screen lists no schedule
    And the schedule "Call the bank" is no longer stored

  Scenario: running a missed reminder inserts exactly one job, which the worker delivers
    Given the user scheduled the reminder "Call the bank" at 09:01
    And Kleia stays closed until 09:10
    And Kleia starts
    And the schedule "Call the bank" is missed
    When the user runs "Call the bank" on the schedules screen
    Then the schedules screen lists:
      | text          | kind     | phase | due              | cron |
      | Call the bank | reminder | fired | 2026-11-23T09:01 |      |
    And within 30 seconds the reminder "Call the bank" is delivered
    And the notification names the schedule "Call the bank" and carries no text
    And the schedule "Call the bank" has exactly one job, succeeded

  Scenario: running the same reminder a second time is refused, and no second job is inserted
    Given the user scheduled the reminder "Call the bank" at 09:01
    And Kleia stays closed until 09:10
    And Kleia starts
    And the schedule "Call the bank" is missed
    And the user ran "Call the bank" on the schedules screen
    When the user runs "Call the bank" on the schedules screen
    Then the schedules screen refuses "Call the bank" with the error code "schedule.state"
    And the schedule "Call the bank" has exactly one job

  Scenario: running a missed cron whose previous job is still queued is refused
    Given the user scheduled the reminder "Stretch" with the cron "*/5 * * * *"
    And the clock reaches 09:12
    And the occurrence of "Stretch" due at 09:05 got a job that is still queued
    And the occurrence of "Stretch" due at 09:10 was missed
    When the user runs "Stretch" on the schedules screen
    Then the schedules screen refuses "Stretch" with the error code "schedule.job_pending"
    And the schedule "Stretch" has exactly one job, queued
    And the schedule "Stretch" is missed

  Scenario: running a missed agent task inserts one job, which fails while scheduled turns are not wired
    Given the conversation "conv-1" scheduled the agent task "Summarise my inbox" at 09:01
    And Kleia stays closed until 09:10
    And Kleia starts
    And the schedule "Summarise my inbox" is missed
    When the user runs "Summarise my inbox" through the schedules service
    Then within 30 seconds the user is told that the schedule "Summarise my inbox" failed, in the conversation "conv-1"
    And the schedule "Summarise my inbox" has exactly one job, failed
    And the schedule "Summarise my inbox" is no longer stored
    And no reminder is delivered
