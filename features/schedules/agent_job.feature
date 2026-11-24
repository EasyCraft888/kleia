# language: en
@E22-4
Feature: A scheduled agent task runs as an ordinary turn
  When an agent schedule falls due, the worker sends its text as a user
  message on the conversation it was created in, exactly as if the user had
  typed it: the same model, the same tools, the same security core. The job
  succeeds as soon as the turn is accepted; it is never run twice, even if
  Kleia quits afterwards. When the turn ends, the user is told it finished,
  or that it failed; stopping the turn tells nothing. A conversation busy
  with another turn puts the job back in the queue for one minute later,
  without sending anything. A tool that needs confirmation asks in the chat
  dialog, like any turn; quitting drops that dialog and the call is not
  replayed. No notification carries text: it names the schedule, and a
  click opens the conversation. Cancelling a schedule fails its job still
  waiting in the queue, silently; deleting a conversation cancels its agent
  schedules. The clock reads Monday 23 November 2026, 09:00, local time,
  when each scenario begins.

  Background:
    Given the user has the conversation "conv-1"

  Scenario: a due agent task is accepted as a user turn, then the user is told it finished
    Given the conversation "conv-1" scheduled the agent task "Summarise my inbox" at 09:01
    And the model will answer "Here is your summary."
    And Kleia is running
    When the clock reaches 09:01
    Then the schedule "Summarise my inbox" has exactly one job, succeeded
    And the conversation "conv-1" holds the user's message "Summarise my inbox", then the answer "Here is your summary."
    And within 30 seconds the user is told that the schedule "Summarise my inbox" finished, in the conversation "conv-1"
    And the conversation "conv-1" is still clean

  Scenario: a busy conversation puts the job back in the queue for one minute later
    Given the user's own turn "What changed?" is still running in the conversation "conv-1"
    And the conversation "conv-1" scheduled the agent task "Summarise my inbox" at 09:01
    And Kleia is running
    When the clock reaches 09:01
    Then the job of "Summarise my inbox" is back in the queue, not before 09:02
    And the model received only the request of the user's own turn
    And once the user stops their own turn, the conversation "conv-1" holds only their message "What changed?"

  Scenario: cancelling a schedule whose job waits on a busy conversation stops that job
    Given the user's own turn "What changed?" is still running in the conversation "conv-1"
    And the conversation "conv-1" scheduled the agent task "Summarise my inbox" with the cron "1 9 * * *"
    And Kleia is running
    And the clock reaches 09:01
    And the job of "Summarise my inbox" is back in the queue, not before 09:02
    When the user cancels "Summarise my inbox" on the schedules screen
    And the clock reaches 09:03
    Then the schedules screen lists no schedule
    And the job of "Summarise my inbox" is failed
    And the model received only the request of the user's own turn
    And the user is told nothing about "Summarise my inbox"
    And once the user stops their own turn, the conversation "conv-1" holds only their message "What changed?"

  Scenario: a tool that needs confirmation during a scheduled turn asks in the chat dialog
    Given the conversation "conv-1" scheduled the agent task "Tidy my downloads" at 09:01
    And the model will ask to run "files.organise", which needs the user's confirmation
    And Kleia is running
    When the clock reaches 09:01
    Then the user is asked in the conversation "conv-1" to confirm "files.organise" in the chat dialog
    And the schedule "Tidy my downloads" has exactly one job, succeeded

  Scenario: quitting while a scheduled turn waits for confirmation drops the dialog and replays nothing
    Given the conversation "conv-1" scheduled the agent task "Tidy my downloads" at 09:01
    And the model will ask to run "files.organise", which needs the user's confirmation
    And Kleia is running
    And the clock reaches 09:01
    And the user is asked in the conversation "conv-1" to confirm "files.organise" in the chat dialog
    When Kleia quits and starts again at 09:10
    Then the schedule "Tidy my downloads" has exactly one job, succeeded
    And the user is not told that the schedule "Tidy my downloads" failed
    And no confirmation is pending
    And the tool "files.organise" never ran and the model received no new request

  Scenario: running a missed agent task from the schedules service goes through the same turn
    Given the conversation "conv-1" scheduled the agent task "Summarise my inbox" at 09:01
    And the model will answer "Here is your summary."
    And Kleia stays closed until 09:10
    And Kleia starts
    And the schedule "Summarise my inbox" is missed
    When the user runs "Summarise my inbox" through the schedules service
    Then the schedule "Summarise my inbox" has exactly one job, succeeded
    And the conversation "conv-1" holds the user's message "Summarise my inbox", then the answer "Here is your summary."
    And within 30 seconds the user is told that the schedule "Summarise my inbox" finished, in the conversation "conv-1"

  Scenario: the user stopping a scheduled turn is told neither that it finished nor that it failed
    Given the conversation "conv-1" scheduled the agent task "Summarise my inbox" at 09:01
    And the model will keep answering until stopped
    And Kleia is running
    And the clock reaches 09:01
    And the scheduled turn "Summarise my inbox" is running in the conversation "conv-1"
    When the user stops the turn in the conversation "conv-1"
    Then the user is told neither that "Summarise my inbox" finished nor that it failed

  Scenario: deleting a conversation cancels its agent schedules
    Given the user has the conversation "conv-2"
    And the conversation "conv-1" scheduled the agent task "Summarise my inbox" at 09:30
    And the conversation "conv-1" scheduled the agent task "Draft the reply" at 10:00
    And the conversation "conv-2" scheduled the agent task "Plan the week" at 09:30
    And Kleia is running
    When the user deletes the scheduled conversation "conv-1"
    Then the schedules screen lists:
      | text          | kind       | phase   | due              | cron |
      | Plan the week | agent_turn | pending | 2026-11-23T09:30 |      |

  Scenario: with no model configured the job fails and the user is told in the conversation
    Given no model is configured
    And the conversation "conv-1" scheduled the agent task "Summarise my inbox" at 09:01
    And Kleia is running
    When the clock reaches 09:01
    Then within 30 seconds the user is told that the schedule "Summarise my inbox" failed, in the conversation "conv-1"
    And the schedule "Summarise my inbox" has exactly one job, failed
    And the model was never called
