# language: en
@E22-3
Feature: The agent creates a schedule
  The model adds a schedule from the conversation with the tool
  schedules.create: a reminder or an agent schedule, at a local wall time
  written YYYY-MM-DDTHH:MM or on a five-field cron expression, with its
  text. An agent schedule is attached to the conversation it was created
  in. The tool goes through the security core: by default it asks the
  user every time, once only, never "for this session", even in a clean
  conversation; a tainted conversation asks even when the user's rules
  let it run on its own; a forbidden rule refuses it before anything
  else. The
  schedule is checked before the user is asked: an invalid one comes back
  to the model as an error code, without any dialog, and nothing is
  written. A confirmed call writes exactly one schedule and no job, and
  tells the model the local time it stored, with its offset. The clock
  reads Monday 23 November 2026, 09:00, local time, when each scenario
  begins.

  Scenario: a confirmed one-shot reminder writes one schedule and no job
    When the model schedules the reminder "Call the bank" at "2026-11-24T09:00" in the conversation "conv-1"
    Then the user was asked once to confirm "schedules.create", before the schedule was written
    And the schedule call succeeds
    And the stored schedules are:
      | kind     | text          | conversation | due              | cron |
      | reminder | Call the bank |              | 2026-11-24T09:00 |      |
    And no job is written
    And the model is told the id of "Call the bank" and its local time "2026-11-24T09:00" with its offset
    And the journal records one approved and successful call of "schedules.create"

  Scenario: a confirmed agent schedule on a cron is attached to its conversation
    When the model schedules the agent task "Summarise my inbox" with the cron "0 9 * * 1" in the conversation "conv-1"
    Then the user was asked once to confirm "schedules.create", before the schedule was written
    And the schedule call succeeds
    And the stored schedules are:
      | kind       | text               | conversation | due              | cron      |
      | agent_turn | Summarise my inbox | conv-1       | 2026-11-30T09:00 | 0 9 * * 1 |
    And no job is written
    And the model is told the id of "Summarise my inbox", the cron "0 9 * * 1" and its next local time "2026-11-30T09:00" with its offset
    And the journal records one approved and successful call of "schedules.create"

  Scenario: the user refuses the schedule and nothing is written
    Given the user refuses the confirmation of the schedule tool
    When the model schedules the reminder "Call the bank" at "2026-11-24T09:00" in the conversation "conv-1"
    Then the schedule call ends "rejected"
    And nothing is scheduled

  Scenario: a forbidden rule refuses the schedule before any check or dialog
    Given the user's rules forbid "schedules.create"
    When the model schedules the reminder "Call the bank" at "2026-11-24T09:00" in the conversation "conv-1"
    Then the schedule call ends "forbidden"
    And the schedule was neither checked nor shown to the user
    And nothing is scheduled

  Scenario: a clean conversation is asked once only, never for the session
    When the model schedules the reminder "Call the bank" at "2026-11-24T09:00" in the conversation "conv-1"
    Then the user is asked to confirm "schedules.create" because of the rules, with only the choice "once"

  Scenario: a tainted conversation still asks, once only, even when the rules let the tool run on its own
    Given the user's rules let "schedules.create" run without asking
    And the conversation "conv-1" already contains external content
    When the model schedules the reminder "Call the bank" at "2026-11-24T09:00" in the conversation "conv-1"
    Then the user is asked to confirm "schedules.create" because the conversation is tainted, with only the choice "once"
    And the schedule call succeeds
    And the stored schedules are:
      | kind     | text          | conversation | due              | cron |
      | reminder | Call the bank |              | 2026-11-24T09:00 |      |

  Scenario: an invalid cron is refused with its code, before any dialog
    When the model schedules the reminder "Weekly review" with the cron "@weekly" in the conversation "conv-1"
    Then the schedule call ends "invalid_args" and the model reads "schedule.cron_invalid"
    And the user was not asked to confirm anything
    And nothing is scheduled

  Scenario: an agent schedule in an incognito conversation is refused before the dialog
    Given the conversation "conv-1" was opened in incognito
    When the model schedules the agent task "Summarise my inbox" at "2026-11-24T09:00" in the conversation "conv-1"
    Then the schedule call ends "invalid_args" and the model reads "schedule.incognito"
    And the user was not asked to confirm anything
    And nothing is scheduled

  Scenario: a time already past is refused with the current local date and time
    When the model schedules the reminder "Call the bank" at "2026-11-23T08:30" in the conversation "conv-1"
    Then the schedule call ends "invalid_args" and the model reads "schedule.time_past now="
    And the model reads the current local date and time, Monday 2026-11-23T09:00 with its offset
    And the user was not asked to confirm anything
    And nothing is scheduled
