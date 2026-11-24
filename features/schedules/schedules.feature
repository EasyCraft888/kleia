# language: en
@E22-1
Feature: Schedules fire through one job each
  A schedule says when; a job says do this once. Schedules and jobs live in
  one local database, data/schedules.db. While Kleia runs, a cron loop
  watches the schedules: a schedule it observes due within one minute
  becomes exactly one job, in the same transaction that consumes the
  occurrence, and the loop notifies nothing itself. A worker claims the job
  and delivers it: a reminder sends the notification schedule.due, which
  names the schedule and never carries its text. A schedule that came due
  while Kleia was closed, or that is observed more than one minute late,
  is missed: it gets no job, and the user hears of it once. A job left
  running when Kleia stopped is failed at the next start and never claimed
  again. The clock reads Monday 23 November 2026, 09:00, local time, when
  each scenario begins.

  Scenario: a reminder due while Kleia runs is delivered once
    Given the user scheduled the reminder "Call the bank" at 09:01
    And Kleia is running
    When the clock reaches 09:01
    Then within 30 seconds the reminder "Call the bank" is delivered
    And the notification names the schedule "Call the bank" and carries no text
    And the schedule "Call the bank" has exactly one job, succeeded
    And the schedule "Call the bank" is fired

  Scenario: reminders that came due while Kleia was closed are missed
    Given the user scheduled the reminder "Call the bank" at 09:01
    And the user scheduled the reminder "Water the plants" at 09:02
    And Kleia stays closed until 09:10
    When Kleia starts
    Then the schedule "Call the bank" is missed
    And the schedule "Water the plants" is missed
    And the schedule "Call the bank" has no job
    And the schedule "Water the plants" has no job
    And the user is told once that schedules were missed

  Scenario: a reminder observed more than one minute late is missed
    Given the user scheduled the reminder "Call the bank" at 09:01
    And Kleia is running
    When the machine sleeps and the clock jumps to 09:06 at once
    Then the schedule "Call the bank" is missed
    And the schedule "Call the bank" has no job
    And no reminder is delivered

  Scenario: a cancelled reminder is never delivered
    Given the user scheduled the reminder "Call the bank" at 09:01
    And the user scheduled the reminder "Water the plants" at 09:01
    And Kleia is running
    And the user cancelled the schedule "Water the plants"
    When the clock reaches 09:01
    Then within 30 seconds the reminder "Call the bank" is delivered
    And the schedule "Water the plants" has no job
    And no reminder "Water the plants" is delivered

  Scenario: a job left running when Kleia stopped is failed, never claimed again
    Given the user scheduled the reminder "Call the bank" at 09:01
    And the clock reaches 09:01
    And the job of "Call the bank" was claimed and Kleia stopped before delivering it
    When Kleia starts again on the same database
    Then the job of "Call the bank" is failed
    And the user is told that the schedule "Call the bank" failed, on the schedules screen
    And five minutes later the job of "Call the bank" is still failed and no reminder was delivered

  Scenario Outline: a cron expression that is not five plain fields is refused
    When the user schedules the reminder "Weekly review" with the cron "<cron>"
    Then the schedule is refused with the code "schedule.cron_invalid"
    And no schedule and no job are written

    Examples:
      | cron                      |
      | @daily                    |
      | 0 9 * * 1 *               |
      | TZ=Europe/Paris 0 9 * * 1 |
      | 61 25 * * *               |
      | every monday at nine      |

  Scenario: an agent job fails while scheduled turns are not wired yet
    Given the conversation "conv-1" scheduled the agent task "Summarise my inbox" at 09:01
    And Kleia is running
    When the clock reaches 09:01
    Then within 30 seconds the user is told that the schedule "Summarise my inbox" failed, in the conversation "conv-1"
    And the schedule "Summarise my inbox" has exactly one job, failed
    And no reminder is delivered
