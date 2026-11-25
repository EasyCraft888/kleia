# language: en
@E37-3
Feature: Sub-agents in the thread
  A delegation returns at once, but its block stays running while its
  sub-agent works, and shows the sub-agent's end when it comes. Each
  confirmation a sub-agent asks lands on its own delegate block, by its
  delegate call, whatever the tool: two sub-agents asking for the same tool
  each mark their own block. A sub-agent stopped because the answer ended
  says so on its block.

  Scenario: a delegate block stays running until its sub-agent ends, then shows its answer
    Given an open conversation where the assistant delegated to "minutes"
    Then the delegate block of "minutes" stays "Running"
    When the sub-agent "minutes" ends with the answer "Minutes: approved."
    Then the delegate block of "minutes" shows "Succeeded"
    When I expand the delegate block of "minutes"
    Then the result "Minutes: approved." is shown

  Scenario: a confirmation asked by a sub-agent lands on its delegate block
    Given an open conversation where the assistant delegated to "minutes"
    When the sub-agent "minutes" asks to confirm "notes.create"
    Then the delegate block of "minutes" shows "Awaiting validation"
    When the confirmation of "minutes" is answered
    Then the delegate block of "minutes" is "Running" again

  Scenario: two sub-agents asking for the same tool each mark their own delegate block
    Given an open conversation where the assistant delegated to "minutes" and "summary"
    When the sub-agents "summary" then "minutes" ask to confirm "notes.create"
    Then the delegate blocks of "summary" and "minutes" both show "Awaiting validation"
    When the confirmation of "summary" is answered
    Then the delegate block of "summary" shows "Running"
    And the delegate block of "minutes" still shows "Awaiting validation"

  Scenario: a sub-agent stopped because the answer ended says so on its delegate block
    Given an open conversation where the assistant delegated to "research"
    When the sub-agent "research" is stopped because the answer ended
    Then the delegate block of "research" shows "Stopped: the answer ended"
