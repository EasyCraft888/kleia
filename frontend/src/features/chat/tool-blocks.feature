# language: en
@E7-4
Feature: Tool call blocks
  Each tool call shows its action (F1-8), status and duration, and expands to
  its tool, arguments and result.

  Scenario: a running tool cannot be expanded yet
    Given the tool "email.send" is running on "Q3 quote"
    Then the block shows "Sending email", "Q3 quote" and "Running"
    And the block cannot be expanded

  Scenario: a finished tool expands to its arguments and result
    Given the tool "tasks.list" succeeded in 400 ms with the result "4 tasks"
    Then the block shows "Succeeded" and "0.4 s"
    When I expand the block
    Then the arguments and the result "4 tasks" are shown

  Scenario: a refused tool
    Given the tool "files.delete" was refused
    Then the block shows "Refused"

  Scenario: a failed tool shows its error from its code
    Given the tool "files.read" failed with the code "tool.failed"
    When I expand the block
    Then the block shows "Error"
    And the error "The tool failed." is shown

  Scenario: a tool called by a sub-agent awaiting validation
    Given the sub-agent "research" calls "email.send", awaiting validation
    Then the block shows "research → Sending email" and "Awaiting validation"

  Scenario: the block is translated
    Given the tool "tasks.list" succeeded in 400 ms, shown in "fr"
    Then the block shows "Réussi" and "0,4 s"

  @E25-5
  Scenario: a memory refused during an incognito conversation says why
    Given the tool "memory.save" failed with the code "memory.incognito"
    When I expand the block
    Then the error "No memory is saved during an incognito conversation." is shown
