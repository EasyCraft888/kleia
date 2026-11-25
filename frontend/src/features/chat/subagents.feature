# language: en
Feature: Sub-agents in the thread
  A delegation returns at once, but its block stays running while its
  sub-agent works, and shows the sub-agent's end when it comes. Each
  confirmation a sub-agent asks lands on its own delegate block, by its
  delegate call, whatever the tool: two sub-agents asking for the same tool
  each mark their own block. A sub-agent stopped because the answer ended
  says so on its block.

  While its sub-agent works, a delegate block shows the sub-agent's name,
  its model, its current step (the tool it runs, "Thinking" between calls,
  "Awaiting your confirmation" while one is pending) and a Cancel button; a
  click cancels that sub-agent alone, and its block reads "Cancelled by you".

  @E37-3
  Scenario: a delegate block stays running until its sub-agent ends, then shows its answer
    Given an open conversation where the assistant delegated to "minutes"
    Then the delegate block of "minutes" stays "Running"
    When the sub-agent "minutes" ends with the answer "Minutes: approved."
    Then the delegate block of "minutes" shows "Succeeded"
    When I expand the delegate block of "minutes"
    Then the result "Minutes: approved." is shown

  @E37-3
  Scenario: a confirmation asked by a sub-agent lands on its delegate block
    Given an open conversation where the assistant delegated to "minutes"
    When the sub-agent "minutes" asks to confirm "notes.create"
    Then the delegate block of "minutes" shows "Awaiting validation"
    When the confirmation of "minutes" is answered
    Then the delegate block of "minutes" is "Running" again

  @E37-3
  Scenario: two sub-agents asking for the same tool each mark their own delegate block
    Given an open conversation where the assistant delegated to "minutes" and "summary"
    When the sub-agents "summary" then "minutes" ask to confirm "notes.create"
    Then the delegate blocks of "summary" and "minutes" both show "Awaiting validation"
    When the confirmation of "summary" is answered
    Then the delegate block of "summary" shows "Running"
    And the delegate block of "minutes" still shows "Awaiting validation"

  @E37-3
  Scenario: a sub-agent stopped because the answer ended says so on its delegate block
    Given an open conversation where the assistant delegated to "research"
    When the sub-agent "research" is stopped because the answer ended
    Then the delegate block of "research" shows "Stopped: the answer ended"

  @E37-4
  Scenario: while it works, the delegate block shows the sub-agent's name, model, step and a Cancel button
    Given an open conversation where the assistant delegated to "research" on "openai/gpt"
    Then the delegate block of "research" reads "research", "openai/gpt" and "Thinking"
    And the delegate block of "research" offers the button "Cancel sub-agent research"

  @E37-4
  Scenario: the step of a sub-agent follows its calls and its confirmations
    Given an open conversation where the assistant delegated to "research" on "openai/gpt"
    When the sub-agent "research" runs "notes.read"
    Then the step of "research" reads "notes.read"
    When the call of "research" returns
    Then the step of "research" is back to "Thinking"
    When the sub-agent "research" asks to confirm "notes.create"
    Then the step of "research" turns to "Awaiting your confirmation"

  @E37-4
  Scenario: Cancel asks to cancel that sub-agent alone, by its delegate call
    Given an open conversation where the assistant delegated to "research" on "openai/gpt"
    When I click "Cancel sub-agent research"
    Then the sub-agent of the delegate call of "research" is cancelled in the conversation "c1"

  @E37-4
  Scenario: a sub-agent cancelled by the user says so, without its model, step or Cancel button
    Given an open conversation where the assistant delegated to "research" on "openai/gpt"
    When the sub-agent "research" ends cancelled by the user
    Then the delegate block of "research" shows "Cancelled by you"
    And the delegate block of "research" no longer shows "openai/gpt", a step or a Cancel button
