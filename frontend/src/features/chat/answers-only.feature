# language: en
Feature: Answers only
  A toggle in the conversation header hides the agent's steps (tool blocks,
  waits, step indicator, usage) and keeps only its answers. Display only:
  the agent works the same. While it works without writing, a pulsing star
  and a changing word say so.

  Scenario: the steps are shown by default
    Given an open conversation
    When I send "List my tasks"
    And the agent runs the tool "tasks.list"
    Then the tool block "Listing tasks" is shown

  Scenario: the answers only hide the steps
    Given an open conversation
    And I switch to the answers only
    When I send "List my tasks"
    And the agent runs the tool "tasks.list"
    Then no tool block is shown
    And the assistant is shown at work
    When the assistant streams "Four tasks remain." and finishes
    Then the answer reads "Four tasks remain."
    And no tool block is shown

  Scenario: the choice is remembered
    Given an open conversation
    And I switch to the answers only
    When I open the conversation again
    Then the answers only are still chosen

  Scenario: the working word changes while the agent works
    Given the assistant is at work
    Then the working word reads "Thinking…"
    When a few seconds pass
    Then the working word now reads "Analysing…"
